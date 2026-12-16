package collector

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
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
)

// nlbwClient is one row of "nlbw -c json -g mac".
type nlbwClient struct {
	MAC     string // lower case, "aa:bb:cc:dd:ee:ff"
	RxBytes uint64 // received by the client in the current accounting period
	TxBytes uint64 // sent by the client in the current accounting period
}

// parseNlbw reads the JSON written by "nlbw -c json -g mac":
// {"columns":["mac","conns","rx_bytes","rx_pkts","tx_bytes","tx_pkts"],"data":[[...],...]}.
// Columns are located by name; nlbwmon's client.c prints the MAC as a string
// and every counter as an unsigned integer (PRIu64).
//
// Rows come back in output order. The all-zero MAC (nlbwmon's "unknown") is
// skipped. Rows of the wrong length or with an unusable MAC or counter are
// skipped too, but when data rows exist and none of them is usable while
// some were malformed, parseNlbw fails: a changed output format must not
// look like "no clients". Repeated MACs are summed, saturating at the uint64
// maximum. At most maxParsedClients distinct MACs are kept: rows of further
// MACs are dropped in output order, whatever their traffic, so the caller's
// top-N selection only sees the first maxParsedClients MACs.
//
// The counters are raw: they restart from zero when nlbwmon starts a new
// accounting period and can go back after it restarts, which the caller has
// to handle.
func parseNlbw(b []byte) ([]nlbwClient, error) {
	var doc struct {
		Columns []string          `json:"columns"`
		Data    []json.RawMessage `json:"data"` // rows, decoded one at a time
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		var se *json.SyntaxError
		if errors.As(err, &se) {
			return nil, fmt.Errorf("nlbw: output is not JSON (offset %d)", se.Offset)
		}
		return nil, errNlbwShape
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
	out := []nlbwClient{}
	var cells []json.RawMessage // reused for every row
	bad := false
	for _, rawRow := range doc.Data {
		if json.Unmarshal(rawRow, &cells) != nil {
			return nil, errNlbwShape // a row that is not an array
		}
		if len(cells) != len(doc.Columns) {
			bad = true
			continue
		}
		var raw string
		if json.Unmarshal(cells[mi], &raw) != nil {
			bad = true
			continue
		}
		mac, ok := normalizeMAC(raw)
		if !ok {
			bad = bad || raw != "00:00:00:00:00:00"
			continue
		}
		rx, errRx := strconv.ParseUint(string(cells[ri]), 10, 64)
		tx, errTx := strconv.ParseUint(string(cells[ti]), 10, 64)
		if errRx != nil || errTx != nil {
			bad = true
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
	if bad && len(out) == 0 {
		return nil, errors.New("nlbw: no usable rows")
	}
	return out, nil
}

var errNlbwShape = errors.New("nlbw: output is not the expected JSON")

func addSat(a, b uint64) uint64 {
	if a > math.MaxUint64-b {
		return math.MaxUint64
	}
	return a + b
}

// normalizeMAC returns a 6-octet Ethernet address written as
// "aa:bb:cc:dd:ee:ff" or "aa-bb-cc-dd-ee-ff" (either case, one separator)
// in lower case with colons. Every other form and the all-zero address are
// rejected.
func normalizeMAC(s string) (string, bool) {
	if len(s) != 17 || s[2] != ':' && s[2] != '-' {
		return "", false
	}
	var b [17]byte
	zero := true
	for i := 0; i < len(b); i++ {
		c := s[i]
		if i%3 == 2 {
			if c != s[2] {
				return "", false
			}
			b[i] = ':'
			continue
		}
		switch {
		case '0' <= c && c <= '9', 'a' <= c && c <= 'f':
		case 'A' <= c && c <= 'F':
			c += 'a' - 'A'
		default:
			return "", false
		}
		zero = zero && c == '0'
		b[i] = c
	}
	if zero {
		return "", false
	}
	return string(b[:]), true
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
// controls (validate.IsBidiControl, the set hub/display strips too) and
// keeps maxHostnameLen characters. Host names come from any device on the
// LAN.
func cleanHostname(s string) string {
	s = validate.CleanString(s, maxHostnameLen)
	if !strings.ContainsFunc(s, validate.IsBidiControl) {
		return s
	}
	return strings.Map(func(r rune) rune {
		if validate.IsBidiControl(r) {
			return -1
		}
		return r
	}, s)
}
