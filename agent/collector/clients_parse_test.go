package collector

// Fixture provenance: testdata/nlbw/*.json and testdata/dhcp.leases are
// synthetic. They follow the formats written by nlbwmon's client.c
// (handle_json for "nlbw -c json -g mac") and dnsmasq's lease.c
// (lease_update_file); the addresses, counters and host names are made up
// and come from no real network or user.

import (
	"bytes"
	"fmt"
	"math"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/tsix2019/omniviewplus/proto/validate"
)

func TestParseNlbwGroupedByMAC(t *testing.T) {
	rows, err := parseNlbw([]byte(fixture(t, "nlbw/t0.json")))
	if err != nil {
		t.Fatal(err)
	}
	want := []nlbwClient{
		{MAC: "a4:83:e7:12:34:56", RxBytes: 734003200, TxBytes: 52428800},
		{MAC: "3c:22:fb:aa:bb:01", RxBytes: 125829120, TxBytes: 10485760},
		{MAC: "b8:27:eb:01:02:03", RxBytes: 1048576, TxBytes: 524288},
	}
	if len(rows) != len(want) {
		t.Fatalf("rows = %+v, want %+v (the all-zero MAC must be skipped)", rows, want)
	}
	for i := range want {
		if rows[i] != want[i] {
			t.Errorf("row %d = %+v, want %+v", i, rows[i], want[i])
		}
	}
}

func TestParseNlbwNormalizesMACs(t *testing.T) {
	rows, err := parseNlbw([]byte(fixture(t, "nlbw/t1.json")))
	if err != nil {
		t.Fatal(err)
	}
	if rows[1].MAC != "3c:22:fb:aa:bb:01" {
		t.Errorf("MAC = %q, want lower case", rows[1].MAC)
	}
}

func TestParseNlbwUsesColumnNamesAndSumsDuplicates(t *testing.T) {
	rows, err := parseNlbw([]byte(fixture(t, "nlbw/reordered.json")))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0] != (nlbwClient{MAC: "a4:83:e7:12:34:56", RxBytes: 1500, TxBytes: 150}) {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestParseNlbwErrors(t *testing.T) {
	for name, in := range map[string]string{
		"not json":       `nlbw: Unable to connect to ubus`,
		"missing column": `{"columns":["mac","conns"],"data":[]}`,
	} {
		if _, err := parseNlbw([]byte(in)); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	rows, err := parseNlbw([]byte(`{"columns":["mac","rx_bytes","tx_bytes"],"data":[]}`))
	if err != nil || len(rows) != 0 {
		t.Errorf("empty data = %v, %v", rows, err)
	}
}

func TestParseDHCPLeases(t *testing.T) {
	got := parseDHCPLeases(strings.NewReader(fixture(t, "dhcp.leases")))
	want := map[string]dhcpLease{
		"a4:83:e7:12:34:56": {IP: "192.168.1.23", Hostname: "Alice-iPhone"},
		"3c:22:fb:aa:bb:01": {IP: "192.168.1.40", Hostname: ""},
		"b8:27:eb:01:02:03": {IP: "192.168.1.50", Hostname: "raspberrypi"},
	}
	if len(got) != len(want) {
		t.Fatalf("leases = %+v (IPv6 and duid lines must be skipped)", got)
	}
	for mac, l := range want {
		if got[mac] != l {
			t.Errorf("lease %s = %+v, want %+v", mac, got[mac], l)
		}
	}
	if len(readDHCPLeases("testdata/does-not-exist")) != 0 {
		t.Error("a missing lease file must give an empty map")
	}
}

func TestNormalizeMAC(t *testing.T) {
	for in, want := range map[string]string{
		"A4:83:E7:12:34:56": "a4:83:e7:12:34:56",
		"a4-83-e7-12-34-56": "a4:83:e7:12:34:56",
	} {
		if got, ok := normalizeMAC(in); !ok || got != want {
			t.Errorf("normalizeMAC(%q) = %q, %v", in, got, ok)
		}
	}
	for _, bad := range []string{"", "00:00:00:00:00:00", "2343781", "01:02:03:04:05:06:07:08", "zz:83:e7:12:34:56"} {
		if _, ok := normalizeMAC(bad); ok {
			t.Errorf("normalizeMAC(%q) accepted a bad address", bad)
		}
	}
}

func TestParseNlbwAfterPeriodReset(t *testing.T) {
	// The accounting period rolled over: a4… starts again from zero. The
	// parser reports the raw counters; the collector handles the drop.
	rows, err := parseNlbw([]byte(fixture(t, "nlbw/reset.json")))
	if err != nil {
		t.Fatal(err)
	}
	want := []nlbwClient{
		{MAC: "a4:83:e7:12:34:56", RxBytes: 1000, TxBytes: 500},
		{MAC: "3c:22:fb:aa:bb:01", RxBytes: 137829120, TxBytes: 11685760},
	}
	if len(rows) != 2 || rows[0] != want[0] || rows[1] != want[1] {
		t.Fatalf("rows = %+v, want %+v", rows, want)
	}
}

func TestParseNlbwCounters(t *testing.T) {
	const head = `{"columns":["mac","rx_bytes","tx_bytes"],"data":[`
	for _, tc := range []struct {
		name   string
		rx, tx string
		want   *nlbwClient
	}{
		{"max uint64", "18446744073709551615", "0", &nlbwClient{RxBytes: math.MaxUint64}},
		{"zero", "0", "0", &nlbwClient{}},
		{"exponent", "1e3", "2", nil}, // nlbwmon prints PRIu64: integers only
		{"float", "1.0", "2", nil},
		{"beyond uint64", "18446744073709551616", "1", nil},
		{"negative", "-1", "1", nil},
		{"fraction", "1.5", "1", nil},
		{"string", `"100"`, "1", nil},
		{"null", "null", "1", nil},
		{"bool", "true", "1", nil},
	} {
		in := head + `["a4:83:e7:12:34:56",` + tc.rx + `,` + tc.tx + `]]}`
		rows, err := parseNlbw([]byte(in))
		if tc.want == nil {
			// The only row is unusable, so the output is an error.
			if err == nil {
				t.Errorf("%s: rows = %+v, want the row rejected", tc.name, rows)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		tc.want.MAC = "a4:83:e7:12:34:56"
		if len(rows) != 1 || rows[0] != *tc.want {
			t.Errorf("%s: rows = %+v, want %+v", tc.name, rows, *tc.want)
		}
	}
}

func TestParseNlbwDuplicateSumSaturates(t *testing.T) {
	in := `{"columns":["mac","rx_bytes","tx_bytes"],"data":[` +
		`["a4:83:e7:12:34:56",18446744073709551615,5],["A4-83-E7-12-34-56",10,7]]}`
	rows, err := parseNlbw([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	want := nlbwClient{MAC: "a4:83:e7:12:34:56", RxBytes: math.MaxUint64, TxBytes: 12}
	if len(rows) != 1 || rows[0] != want {
		t.Fatalf("rows = %+v, want %+v (no wrap past the maximum)", rows, want)
	}
}

func TestParseNlbwSkipsMalformedRows(t *testing.T) {
	in := `{"columns":["mac","rx_bytes","tx_bytes"],"data":[` +
		`["a4:83:e7:12:34:56",1],` + // short row
		`["a4:83:e7:12:34:56",1,2,3],` + // long row
		`[null,1,2],[42,1,2],["",1,2],` + // MAC not a string or empty
		`["fe80::1",1,2],["01:02:03:04:05:06:07:08",1,2],` + // not an Ethernet address
		`["b8:27:eb:01:02:03",3,4]]}`
	rows, err := parseNlbw([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0] != (nlbwClient{MAC: "b8:27:eb:01:02:03", RxBytes: 3, TxBytes: 4}) {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestParseNlbwNoUsableRows(t *testing.T) {
	// A changed format (here: counters as strings, or another MAC form) must
	// fail rather than look like a router without clients.
	for name, in := range map[string]string{
		"string counters": `{"columns":["mac","rx_bytes","tx_bytes"],"data":[["a4:83:e7:12:34:56","1","2"]]}`,
		"other MAC form":  `{"columns":["mac","rx_bytes","tx_bytes"],"data":[["a483.e712.3456",1,2],["00:00:00:00:00:00",1,2]]}`,
		"short rows":      `{"columns":["mac","rx_bytes","tx_bytes"],"data":[["a4:83:e7:12:34:56",1],null]}`,
		"row not array":   `{"columns":["mac","rx_bytes","tx_bytes"],"data":[{"mac":"a4:83:e7:12:34:56"}]}`,
	} {
		rows, err := parseNlbw([]byte(in))
		if err == nil {
			t.Errorf("%s: rows = %+v, want an error", name, rows)
		} else if strings.Contains(err.Error(), "a4:83") || strings.Contains(err.Error(), "a483") {
			t.Errorf("%s: error %q repeats the MAC", name, err)
		}
	}
	// Only nlbwmon's unknown (all-zero) MAC is not an error: no clients yet.
	rows, err := parseNlbw([]byte(`{"columns":["mac","rx_bytes","tx_bytes"],"data":[["00:00:00:00:00:00",1,2]]}`))
	if err != nil || len(rows) != 0 {
		t.Errorf("all-zero MAC only = %+v, %v; want no rows and no error", rows, err)
	}
}

func TestParseNlbwWhitespace(t *testing.T) {
	in := "{ \"columns\" : [ \"mac\" , \"rx_bytes\" , \"tx_bytes\" ] ,\n \"data\" : [ [ \"a4:83:e7:12:34:56\" , 10 , 20 ] ] }\n"
	rows, err := parseNlbw([]byte(in))
	if err != nil || len(rows) != 1 || rows[0] != (nlbwClient{MAC: "a4:83:e7:12:34:56", RxBytes: 10, TxBytes: 20}) {
		t.Fatalf("rows = %+v, %v", rows, err)
	}
}

func TestParseNlbwExtraColumnsAndNullData(t *testing.T) {
	// "-g mac,ip" adds an ip column; the parser only needs its three.
	in := `{"columns":["mac","ip","conns","rx_bytes","rx_pkts","tx_bytes","tx_pkts"],` +
		`"data":[["a4:83:e7:12:34:56","fd00::1:23",1,10,1,20,1]]}`
	rows, err := parseNlbw([]byte(in))
	if err != nil || len(rows) != 1 || rows[0] != (nlbwClient{MAC: "a4:83:e7:12:34:56", RxBytes: 10, TxBytes: 20}) {
		t.Fatalf("rows = %+v, %v", rows, err)
	}
	rows, err = parseNlbw([]byte(`{"columns":["mac","rx_bytes","tx_bytes"],"data":null}`))
	if err != nil || len(rows) != 0 {
		t.Fatalf("null data = %+v, %v", rows, err)
	}
}

func TestParseNlbwTruncatedOutputIsAnError(t *testing.T) {
	full := fixture(t, "nlbw/t0.json")
	for _, n := range []int{0, 1, 40, len(full) / 2, len(strings.TrimSpace(full)) - 1} {
		if _, err := parseNlbw([]byte(full[:n])); err == nil {
			t.Errorf("output cut at %d bytes: no error", n)
		}
	}
}

func TestParseNlbwErrorDoesNotEchoTheOutput(t *testing.T) {
	_, err := parseNlbw([]byte(`{"columns":["mac","rx_bytes","tx_bytes"],"data":[["a4:83:e7:12:34:56",1,2] x`))
	if err == nil || strings.Contains(err.Error(), "a4:83") {
		t.Fatalf("err = %v; want an error without the MAC", err)
	}
}

func TestParseNlbwBoundsTheClients(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"columns":["mac","rx_bytes","tx_bytes"],"data":[`)
	n := maxParsedClients + 10
	for i := 0; i < n; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `["02:00:00:00:%02x:%02x",1,1]`, i>>8, i&0xff)
	}
	b.WriteString(`]}`)
	rows, err := parseNlbw([]byte(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != maxParsedClients {
		t.Fatalf("%d rows from %d MACs, want %d", len(rows), n, maxParsedClients)
	}
	// Rows for MACs already seen still count after the bound is reached.
	in := `{"columns":["mac","rx_bytes","tx_bytes"],"data":[` + strings.TrimSuffix(strings.TrimPrefix(b.String(),
		`{"columns":["mac","rx_bytes","tx_bytes"],"data":[`), `]}`) + `,["02:00:00:00:00:00",5,5]]}`
	rows, err = parseNlbw([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if rows[0].RxBytes != 6 {
		t.Errorf("first MAC rx = %d after a late duplicate, want 6", rows[0].RxBytes)
	}
}

func TestParseDHCPLeasesEdgeCases(t *testing.T) {
	in := strings.Join([]string{
		"",
		"   ",
		"1767225600 a4:83:e7:12:34:56", // truncated line
		"1767225600 a4:83:e7:12:34:56 192.168.1.23", // no host name field
		"1767225600 not-a-mac 192.168.1.24 x *",
		"1767225600 00:00:00:00:00:00 192.168.1.25 zero *",
		"1767225600 02:00:00:00:00:01 fd00::1 v6-in-v4-section *",
		"1767225600 02:00:00:00:00:02 ::ffff:192.168.1.26 mapped *",
		"1767225600 02:00:00:00:00:03 192.168.1.300 bad-ip *",
		"expiry 02:00:00:00:00:04 192.168.1.27 bad-expiry *",
		"1767225600 02:00:00:00:00:05 192.168.1.28 first *",
		"1767225600 02:00:00:00:00:05 192.168.1.29 second *", // duplicate MAC: the later line wins
		"1767225600 02-00-00-00-00-06 192.168.1.30 dashes *",
		"duid 00:01:00:01:2c:5f:1a:0b:3c:22:fb:aa:bb:01",
		"1767225600 T2343781 fd00::1:24 temp-iaid *",
		"1767225600 02:00:00:00:00:07 192.168.1.31 after-duid *", // IPv6 section: never a v4 lease
		"",
	}, "\n")
	got := parseDHCPLeases(strings.NewReader(in))
	checkLeases(t, got)
	want := map[string]dhcpLease{
		"02:00:00:00:00:05": {IP: "192.168.1.29", Hostname: "second"},
		"02:00:00:00:00:06": {IP: "192.168.1.30", Hostname: "dashes"},
	}
	if len(got) != len(want) {
		t.Fatalf("leases = %+v, want %+v", got, want)
	}
	for mac, l := range want {
		if got[mac] != l {
			t.Errorf("lease %s = %+v, want %+v", mac, got[mac], l)
		}
	}
}

func TestParseDHCPLeasesDropsAnUnterminatedLastLine(t *testing.T) {
	// dnsmasq rewrites the file in place, so a reader can see a line cut
	// short ("192.168.1.2" of "192.168.1.23"). Only whole lines count.
	got := parseDHCPLeases(strings.NewReader("1767225600 a4:83:e7:12:34:56 192.168.1.2"))
	if len(got) != 0 {
		t.Fatalf("leases = %+v, want none", got)
	}
}

func TestParseDHCPLeasesCleansHostNames(t *testing.T) {
	long := strings.Repeat("h", 300)
	in := "1 02:00:00:00:00:01 10.0.0.1 evil\x1b[31m\u202eexe.txt *\n" +
		"1 02:00:00:00:00:02 10.0.0.2 " + long + " *\n" +
		"1 02:00:00:00:00:03 10.0.0.3 bad\xffutf8\u2066x *\n"
	got := parseDHCPLeases(strings.NewReader(in))
	checkLeases(t, got)
	for mac, want := range map[string]string{
		"02:00:00:00:00:01": "evil[31mexe.txt",
		"02:00:00:00:00:02": strings.Repeat("h", maxHostnameLen),
		"02:00:00:00:00:03": "badutf8x",
	} {
		if got[mac].Hostname != want {
			t.Errorf("host name for %s = %q, want %q", mac, got[mac].Hostname, want)
		}
	}
}

func TestParseDHCPLeasesSkipsOverlongLines(t *testing.T) {
	in := "1 02:00:00:00:00:01 10.0.0.1 a " + strings.Repeat("c", 3*maxLeaseLine) + "\n" +
		"1 02:00:00:00:00:02 10.0.0.2 b *\n"
	got := parseDHCPLeases(strings.NewReader(in))
	if len(got) != 1 || got["02:00:00:00:00:02"] != (dhcpLease{IP: "10.0.0.2", Hostname: "b"}) {
		t.Fatalf("leases = %+v; want only the line after the overlong one", got)
	}
	// An overlong line at the end of the file is dropped as well.
	got = parseDHCPLeases(strings.NewReader("1 02:00:00:00:00:01 10.0.0.1 a *\n" + strings.Repeat("c", 2*maxLeaseLine)))
	if len(got) != 1 {
		t.Fatalf("leases = %+v", got)
	}
}

func TestParseDHCPLeasesBounds(t *testing.T) {
	var b bytes.Buffer
	for i := 0; b.Len() < maxLeasesBytes+4096; i++ {
		fmt.Fprintf(&b, "1 02:00:00:%02x:%02x:%02x 10.%d.%d.%d h *\n",
			i>>16&0xff, i>>8&0xff, i&0xff, i>>16&0xff, i>>8&0xff, i&0xff)
	}
	got := parseDHCPLeases(&b)
	if len(got) != maxParsedClients {
		t.Fatalf("%d leases, want the bound %d", len(got), maxParsedClients)
	}
	if _, ok := got["02:00:00:00:00:00"]; !ok {
		t.Error("the first lease is missing: the bound must keep the earliest MACs")
	}

	// Only the first maxLeasesBytes are read.
	b.Reset()
	line := "1 02:00:00:00:00:01 10.0.0.1 h *\n"
	b.WriteString(strings.Repeat(line, maxLeasesBytes/len(line)+1))
	b.WriteString("1 02:00:00:00:00:02 10.0.0.2 late *\n")
	if got := parseDHCPLeases(&b); len(got) != 1 {
		t.Fatalf("leases = %+v; a lease past %d bytes was read", got, maxLeasesBytes)
	}
}

func TestNormalizeMACForms(t *testing.T) {
	for in, want := range map[string]string{
		"Ff:fF:ff:ff:ff:ff": "ff:ff:ff:ff:ff:ff",
		"02-00-5E-10-00-01": "02:00:5e:10:00:01",
	} {
		if got, ok := normalizeMAC(in); !ok || got != want {
			t.Errorf("normalizeMAC(%q) = %q, %v", in, got, ok)
		}
	}
	for _, bad := range []string{"T2343781", "fd00::1", " a4:83:e7:12:34:56", "a483.e712.3456",
		"a4:83-e7:12:34:56", "a4.83.e7.12.34.56", "a4:83:e7:12:34:5g", "00-00-00-00-00-00", "a4:83:e7:12:34", "a4:83:e7:12:34:56:", "00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00"} {
		if _, ok := normalizeMAC(bad); ok {
			t.Errorf("normalizeMAC(%q) accepted a bad address", bad)
		}
	}
}

// checkLeases asserts what parseDHCPLeases guarantees for any input.
func checkLeases(t *testing.T, got map[string]dhcpLease) {
	t.Helper()
	if len(got) > maxParsedClients {
		t.Fatalf("%d leases > %d", len(got), maxParsedClients)
	}
	for mac, l := range got {
		if n, ok := normalizeMAC(mac); !ok || n != mac {
			t.Fatalf("key %q is not a normalized MAC", mac)
		}
		if a, err := netip.ParseAddr(l.IP); err != nil || !a.Is4() || a.String() != l.IP {
			t.Fatalf("IP %q is not a plain IPv4 address", l.IP)
		}
		if !utf8.ValidString(l.Hostname) || utf8.RuneCountInString(l.Hostname) > maxHostnameLen {
			t.Fatalf("host name %q is not clean", l.Hostname)
		}
		for _, r := range l.Hostname {
			if unicode.IsControl(r) || validate.IsBidiControl(r) || unicode.IsSpace(r) {
				t.Fatalf("host name %q has %U", l.Hostname, r)
			}
		}
	}
}

func FuzzParseNlbw(f *testing.F) {
	for _, name := range []string{"nlbw/t0.json", "nlbw/t1.json", "nlbw/reset.json", "nlbw/reordered.json"} {
		b, err := testdataBytes(name)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b)
	}
	f.Add([]byte(`{"columns":["mac","rx_bytes","tx_bytes"],"data":[["a4:83:e7:12:34:56",1e300,-0]]}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		rows, err := parseNlbw(b)
		if err != nil {
			return
		}
		if len(rows) > maxParsedClients {
			t.Fatalf("%d rows > %d", len(rows), maxParsedClients)
		}
		seen := map[string]bool{}
		for _, r := range rows {
			if n, ok := normalizeMAC(r.MAC); !ok || n != r.MAC || seen[r.MAC] {
				t.Fatalf("row MAC %q is not a unique normalized MAC", r.MAC)
			}
			seen[r.MAC] = true
		}
	})
}

func FuzzParseDHCPLeases(f *testing.F) {
	b, err := testdataBytes("dhcp.leases")
	if err != nil {
		f.Fatal(err)
	}
	f.Add(b)
	f.Add([]byte("1 02:00:00:00:00:01 10.0.0.1 a\u202eb *\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		checkLeases(t, parseDHCPLeases(bytes.NewReader(b)))
	})
}

// testdataBytes reads a fixture for a fuzz seed (fixture needs a *testing.T).
func testdataBytes(name string) ([]byte, error) {
	return os.ReadFile(filepath.Join("testdata", filepath.FromSlash(name)))
}
