package collector

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"

	"github.com/tsix2019/omniviewplus/proto/validate"
)

// MAC addresses and host names are personal data: nothing here logs them,
// and no error message repeats them.

const (
	maxLeasesBytes   = 1 << 20 // read at most this much of the lease file
	maxLeaseLine     = 2048    // longer lease lines are skipped
	maxHostnameLen   = 63      // characters kept of a lease's host name
	maxParsedClients = 4096    // distinct MACs kept from one nlbw run or lease file
	maxExactCounter  = 1 << 53 // larger float64 values are not exact integers
)

// nlbwClient is one row of "nlbw -c json -g mac".
type nlbwClient struct {
	MAC     string // lower case, "aa:bb:cc:dd:ee:ff"
	RxBytes uint64 // received by the client in the current accounting period
	TxBytes uint64 // sent by the client in the current accounting period
}

// parseNlbw reads the JSON written by "nlbw -c json -g mac":
// {"columns":["mac","conns","rx_bytes","rx_pkts","tx_bytes","tx_pkts"],"data":[[...],...]}.
// Columns are located by name. Rows come back in output order. Rows with an
// unusable MAC (including the all-zero address nlbwmon uses when it cannot
// resolve one) or counter are skipped, repeated MACs are summed (saturating
// at the uint64 maximum) and at most maxParsedClients distinct MACs are kept.
// The counters are raw: they restart from zero when nlbwmon starts a new
// accounting period and can go back after it restarts, which the caller has
// to handle.
func parseNlbw(b []byte) ([]nlbwClient, error) {
	var doc struct {
		Columns []string            `json:"columns"`
		Data    [][]json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		var se *json.SyntaxError
		if errors.As(err, &se) {
			return nil, fmt.Errorf("nlbw: output is not JSON (offset %d)", se.Offset)
		}
		return nil, errors.New("nlbw: output is not the expected JSON")
	}
	col := map[string]int{}
	for i, c := range doc.Columns {
		col[c] = i
	}
	mi, okM := col["mac"]
	ri, okR := col["rx_bytes"]
	ti, okT := col["tx_bytes"]
	if !okM || !okR || !okT {
		return nil, errors.New("nlbw: output lacks the mac, rx_bytes or tx_bytes column")
	}
	index := map[string]int{} // MAC -> position in out
	var out []nlbwClient
	for _, row := range doc.Data {
		if len(row) != len(doc.Columns) {
			continue
		}
		var raw string
		if json.Unmarshal(row[mi], &raw) != nil {
			continue
		}
		mac, ok := normalizeMAC(raw)
		if !ok {
			continue
		}
		rx, okRx := nlbwCount(row[ri])
		tx, okTx := nlbwCount(row[ti])
		if !okRx || !okTx {
			continue
		}
		i, seen := index[mac]
		if !seen {
			if len(out) >= maxParsedClients {
				continue
			}
			i = len(out)
			index[mac] = i
			out = append(out, nlbwClient{MAC: mac})
		}
		out[i].RxBytes = addSat(out[i].RxBytes, rx)
		out[i].TxBytes = addSat(out[i].TxBytes, tx)
	}
	if out == nil {
		out = []nlbwClient{}
	}
	return out, nil
}

// nlbwCount reads a non-negative integer byte counter.
func nlbwCount(raw json.RawMessage) (uint64, bool) {
	s := string(bytes.TrimSpace(raw))
	if v, err := strconv.ParseUint(s, 10, 64); err == nil {
		return v, true
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f < 0 || f > maxExactCounter || f != math.Trunc(f) {
		return 0, false
	}
	return uint64(f), true
}

func addSat(a, b uint64) uint64 {
	if a > math.MaxUint64-b {
		return math.MaxUint64
	}
	return a + b
}

// normalizeMAC returns a 6-byte Ethernet address as "aa:bb:cc:dd:ee:ff".
// The all-zero address and every other length are rejected.
func normalizeMAC(s string) (string, bool) {
	hw, err := net.ParseMAC(strings.TrimSpace(s))
	if err != nil || len(hw) != 6 {
		return "", false
	}
	if bytes.Equal(hw, make(net.HardwareAddr, 6)) {
		return "", false
	}
	return hw.String(), true
}

// dhcpLease is what the dnsmasq lease file says about one client.
type dhcpLease struct {
	IP       string // dotted IPv4
	Hostname string // cleaned; "" when the client sent none
}

// parseDHCPLeases reads a dnsmasq lease file into a map keyed by normalized
// MAC. IPv4 lines are "<expiry> <mac> <ip> <hostname|*> <client-id|*>".
// dnsmasq writes the IPv6 section after them, starting with a "duid" line;
// its lines carry an IAID instead of a MAC, so everything after that line is
// ignored. Only the first maxLeasesBytes are read, lines longer than
// maxLeaseLine are skipped, a last line without a newline is dropped (dnsmasq
// rewrites the file in place, so it may be cut short), a repeated MAC keeps
// its last line and at most maxParsedClients MACs are kept.
func parseDHCPLeases(r io.Reader) map[string]dhcpLease {
	out := map[string]dhcpLease{}
	br := bufio.NewReaderSize(io.LimitReader(r, maxLeasesBytes), maxLeaseLine)
	for {
		line, err := br.ReadSlice('\n')
		if err == bufio.ErrBufferFull {
			for err == bufio.ErrBufferFull {
				_, err = br.ReadSlice('\n')
			}
			if err != nil {
				return out
			}
			continue
		}
		if err != nil {
			return out // EOF: a partial last line is not used
		}
		f := strings.Fields(string(line))
		if len(f) > 0 && f[0] == "duid" {
			return out
		}
		if len(f) < 4 {
			continue
		}
		if _, err := strconv.ParseUint(f[0], 10, 64); err != nil {
			continue
		}
		mac, ok := normalizeMAC(f[1])
		if !ok {
			continue
		}
		ip, err := netip.ParseAddr(f[2])
		if err != nil || !ip.Is4() {
			continue
		}
		if _, seen := out[mac]; !seen && len(out) >= maxParsedClients {
			continue
		}
		host := f[3]
		if host == "*" {
			host = ""
		}
		out[mac] = dhcpLease{IP: ip.String(), Hostname: cleanHostname(host)}
	}
}

// readDHCPLeases parses the lease file at path; an unreadable file gives an
// empty map (the router may not run dnsmasq).
func readDHCPLeases(path string) map[string]dhcpLease {
	f, err := os.Open(path)
	if err != nil {
		return map[string]dhcpLease{}
	}
	defer f.Close()
	return parseDHCPLeases(f)
}

// cleanHostname removes control characters, invalid UTF-8 and the bidi
// controls (the same set hub/display strips) and keeps maxHostnameLen
// characters. Host names come from any device on the LAN.
func cleanHostname(s string) string {
	s = validate.CleanString(s, maxHostnameLen)
	if !strings.ContainsFunc(s, isBidiControl) {
		return s
	}
	return strings.Map(func(r rune) rune {
		if isBidiControl(r) {
			return -1
		}
		return r
	}, s)
}

// isBidiControl reports whether r is a bidirectional embedding, override or
// isolate control (U+202A–U+202E, U+2066–U+2069).
func isBidiControl(r rune) bool {
	return r >= 0x202A && r <= 0x202E || r >= 0x2066 && r <= 0x2069
}
