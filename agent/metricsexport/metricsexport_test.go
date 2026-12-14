package metricsexport

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/agent/collector"
	"github.com/tsix2019/omniviewplus/internal/promtext"
)

var at = time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)

func testSamples() []collector.Sample {
	return []collector.Sample{ // deliberately not grouped by metric
		{Metric: "disk.usage", Label: "/", Value: 80},
		{Metric: "cpu.usage", Value: 12.5},
		{Metric: "net.rx_total", Label: "eth0", Value: 1000},
		{Metric: "disk.usage", Label: "/mnt/a \"b\"\\c\nd", Value: 55},
		{Metric: "mem.total", Value: 16e9},
		{Metric: "disk.usage", Label: "/", Value: 81}, // duplicate series: first one wins
	}
}

func TestWrite_ShapeAndGrouping(t *testing.T) {
	var buf bytes.Buffer
	if err := Write(&buf, testSamples(), at.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	fams, err := promtext.Parse(&buf)
	if err != nil {
		t.Fatalf("output is not valid exposition text: %v", err)
	}
	byName := map[string]promtext.Family{}
	for _, f := range fams {
		byName[f.Name] = f
		if f.Help == "" {
			t.Errorf("%s has no HELP", f.Name)
		}
		for _, s := range f.Samples {
			if s.TS != at.UnixMilli() || len(s.Labels) != 1 {
				t.Errorf("%s sample %+v: want one label and the collection timestamp", f.Name, s)
			}
		}
	}
	if len(fams) != 4 {
		t.Fatalf("families = %d, want 4", len(fams))
	}
	if f := byName["ovp_cpu_usage"]; f.Type != "gauge" || f.Samples[0].Value != 12.5 || f.Samples[0].Labels["label"] != "" {
		t.Fatalf("cpu = %+v", f)
	}
	if f := byName["ovp_net_rx_total"]; f.Type != "counter" || f.Samples[0].Labels["label"] != "eth0" {
		t.Fatalf("net = %+v", f)
	}
	if f := byName["ovp_mem_total"]; f.Type != "untyped" {
		t.Fatalf("mem.total type = %s", f.Type)
	}
	disk := byName["ovp_disk_usage"]
	if len(disk.Samples) != 2 {
		t.Fatalf("disk samples = %+v", disk.Samples)
	}
	seen := map[string]float64{}
	for _, s := range disk.Samples {
		seen[s.Labels["label"]] = s.Value
	}
	if seen["/"] != 80 || seen["/mnt/a \"b\"\\c\nd"] != 55 {
		t.Fatalf("disk values = %v", seen)
	}
}

// Interface names, mount points and container names can be chosen by other
// users or containers on the host; they must stay inside their label value.
func TestWrite_HostileLabels(t *testing.T) {
	hostile := []collector.Sample{
		{Metric: "net.rx_total", Label: "eth0\"} 1\novp_forged 1\n", Value: 1},
		{Metric: "disk.usage", Label: `C:\`, Value: 2},
		{Metric: "container.cpu", Label: "x\\\"\n\r\x00\xff", Value: 3},
		{Metric: "bad metric\nname", Label: "", Value: 4},
	}
	var buf bytes.Buffer
	if err := Write(&buf, hostile, at.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "\novp_forged") {
		t.Fatalf("a label value forged a line:\n%s", buf.String())
	}
	fams, err := promtext.Parse(&buf)
	if err != nil {
		t.Fatalf("output is not valid exposition text: %v\n%s", err, buf.String())
	}
	got := map[string]string{}
	for _, f := range fams {
		for _, s := range f.Samples {
			got[f.Name] = s.Labels["label"]
		}
	}
	want := map[string]string{
		"ovp_net_rx_total":    "eth0\"} 1\novp_forged 1\n",
		"ovp_disk_usage":      `C:\`,
		"ovp_container_cpu":   "x\\\"\n\r\x00\uFFFD",
		"ovp_bad_metric_name": "",
	}
	if len(got) != len(want) {
		t.Fatalf("families = %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s label = %q, want %q", k, got[k], v)
		}
	}
}

// response is a parsed raw HTTP response.
type response struct {
	status int
	header http.Header
	close  bool // Connection: close, which ReadResponse moves out of header
	body   string
}

func parseResponse(t *testing.T, data []byte) response {
	t.Helper()
	resp, err := http.ReadResponse(bufio.NewReader(bytes.NewReader(data)), nil)
	if err != nil {
		t.Fatalf("not an HTTP response: %v\n%q", err, data)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("body: %v\n%q", err, data)
	}
	return response{status: resp.StatusCode, header: resp.Header, close: resp.Close, body: string(body)}
}

// start serves e on a loopback port until the test ends.
func start(t *testing.T, e *Exporter) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, ln, e) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("Serve returned %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Error("Serve did not return after the context was cancelled")
		}
	})
	return ln.Addr().String()
}

// raw sends one raw request and returns everything the server wrote before
// it closed the connection.
func raw(t *testing.T, addr, req string) []byte {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := io.WriteString(c, req); err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(c)
	if err != nil {
		t.Fatalf("read: %v (got %q)", err, data)
	}
	return data
}

func do(t *testing.T, addr, method, path, host string) response {
	t.Helper()
	return parseResponse(t, raw(t, addr, method+" "+path+" HTTP/1.1\r\nHost: "+host+"\r\nUser-Agent: test\r\n\r\n"))
}

func TestExporter_HTTP(t *testing.T) {
	e := New()
	addr := start(t, e)
	get := func(method, path string) response { return do(t, addr, method, path, addr) }

	// Before the first collection: a valid, empty exposition.
	rec := get(http.MethodGet, "/metrics")
	if rec.status != http.StatusOK || rec.body != "" || rec.header.Get("Content-Type") != promtext.ContentType {
		t.Fatalf("empty exporter: %d %q %q", rec.status, rec.body, rec.header.Get("Content-Type"))
	}

	src := testSamples()
	e.Update(src, at)
	src[1].Value = 99 // the exporter must hold its own copy
	rec = get(http.MethodGet, "/metrics")
	if !rec.close || rec.header.Get("Content-Length") != strconv.Itoa(len(rec.body)) {
		t.Fatalf("headers = %v (body %d bytes)", rec.header, len(rec.body))
	}
	fams, err := promtext.Parse(strings.NewReader(rec.body))
	if err != nil || len(fams) != 4 {
		t.Fatalf("after update: %v, %d families", err, len(fams))
	}
	for _, f := range fams {
		if f.Name == "ovp_cpu_usage" && f.Samples[0].Value != 12.5 {
			t.Fatalf("exporter shares the caller's slice: %+v", f.Samples[0])
		}
	}

	// HEAD: the same headers, no body.
	data := raw(t, addr, "HEAD /metrics HTTP/1.1\r\nHost: "+addr+"\r\n\r\n")
	if !bytes.HasSuffix(data, []byte("\r\n\r\n")) {
		t.Fatalf("HEAD response carries a body: %q", data)
	}
	head, err := http.ReadResponse(bufio.NewReader(bytes.NewReader(data)), &http.Request{Method: http.MethodHead})
	if err != nil || head.StatusCode != http.StatusOK || head.Header.Get("Content-Length") != strconv.Itoa(len(rec.body)) ||
		head.Header.Get("Content-Type") != promtext.ContentType {
		t.Fatalf("HEAD = %v %q", err, data)
	}

	// A query string does not change the path.
	if rec := get(http.MethodGet, "/metrics?name[]=x"); rec.status != http.StatusOK {
		t.Fatalf("GET /metrics?query = %d, want 200", rec.status)
	}
	if rec := get(http.MethodPost, "/metrics"); rec.status != http.StatusMethodNotAllowed || rec.header.Get("Allow") != "GET, HEAD" {
		t.Fatalf("POST = %d %v, want 405 with Allow", rec.status, rec.header)
	}
	for _, path := range []string{"/", "/metrics/", "/METRICS", "/metrics/../metrics", "*", "http://127.0.0.1/metrics"} {
		if rec := get(http.MethodGet, path); rec.status != http.StatusNotFound {
			t.Fatalf("GET %s = %d, want 404", path, rec.status)
		}
	}
}

// A9-1: a web page that rebinds its own host name to 127.0.0.1 sends its own
// name in Host. Only IP literals, localhost and the configured name pass.
func TestExporter_HostCheck(t *testing.T) {
	e := New()
	e.AllowHost("Metrics.Lan")
	e.Update(testSamples(), at)
	addr := start(t, e)
	for host, want := range map[string]int{
		"127.0.0.1:9101":       200,
		"127.0.0.1":            200,
		"[::1]:9101":           200,
		"[::1]":                200,
		"192.168.1.5:9101":     200,
		"localhost:9101":       200,
		"LOCALHOST.":           200,
		"metrics.lan:9101":     200,
		"metrics.lan.":         200,
		"evil.example":         403,
		"evil.example:9101":    403,
		"localhost.evil.com":   403,
		"127.0.0.1.nip.io":     403,
		"metrics.lan.evil.com": 403,
		"[evil.example]:9101":  403,
		"":                     400,
	} {
		rec := do(t, addr, "GET", "/metrics", host)
		if rec.status != want {
			t.Errorf("Host %q: %d, want %d", host, rec.status, want)
		}
		if want != 200 && strings.Contains(rec.body, "ovp_") {
			t.Errorf("Host %q: refused response leaks metrics: %q", host, rec.body)
		}
	}
	// The Host check comes before routing, so a rebinding page learns nothing.
	if rec := do(t, addr, "POST", "/nope", "evil.example"); rec.status != 403 {
		t.Errorf("POST /nope with a foreign Host: %d, want 403", rec.status)
	}
	// No Host header, or two of them.
	if rec := parseResponse(t, raw(t, addr, "GET /metrics HTTP/1.1\r\n\r\n")); rec.status != 400 {
		t.Errorf("no Host: %d, want 400", rec.status)
	}
	if rec := parseResponse(t, raw(t, addr, "GET /metrics HTTP/1.1\r\nHost: 127.0.0.1\r\nhost: evil.example\r\n\r\n")); rec.status != 400 {
		t.Errorf("two Hosts: %d, want 400", rec.status)
	}
}

func TestExporter_MalformedRequests(t *testing.T) {
	e := New()
	e.Update(testSamples(), at)
	addr := start(t, e)
	long := strings.Repeat("a", 5000)
	cases := map[string]struct {
		req  string
		want int
	}{
		"bare LF line ends":        {"GET /metrics HTTP/1.1\nHost: 127.0.0.1\n\n", 200},
		"HTTP/1.0":                 {"GET /metrics HTTP/1.0\r\nHost: 127.0.0.1\r\n\r\n", 200},
		"lower-case method":        {"get /metrics HTTP/1.1\r\nHost: 127.0.0.1\r\n\r\n", 405},
		"empty request line":       {"\r\n\r\n", 400},
		"two fields":               {"GET /metrics\r\nHost: 127.0.0.1\r\n\r\n", 400},
		"four fields":              {"GET /metrics HTTP/1.1 x\r\nHost: 127.0.0.1\r\n\r\n", 400},
		"double space":             {"GET  /metrics HTTP/1.1\r\nHost: 127.0.0.1\r\n\r\n", 400},
		"HTTP/2.0":                 {"GET /metrics HTTP/2.0\r\nHost: 127.0.0.1\r\n\r\n", 400},
		"not HTTP":                 {"GET /metrics FTP/1.1\r\nHost: 127.0.0.1\r\n\r\n", 400},
		"binary garbage":           {"\x16\x03\x01\x02\x00\x01\x00\x01\xfc\x03\x03\r\n\r\n", 400},
		"header without colon":     {"GET /metrics HTTP/1.1\r\nHost: 127.0.0.1\r\nbogus\r\n\r\n", 400},
		"space before colon":       {"GET /metrics HTTP/1.1\r\nHost : evil.example\r\n\r\n", 400},
		"empty header name":        {"GET /metrics HTTP/1.1\r\nHost: 127.0.0.1\r\n: x\r\n\r\n", 400},
		"folded header":            {"GET /metrics HTTP/1.1\r\nHost: 127.0.0.1\r\n x\r\n\r\n", 400},
		"long request line":        {"GET /" + long + " HTTP/1.1\r\nHost: 127.0.0.1\r\n\r\n", 414},
		"long header line":         {"GET /metrics HTTP/1.1\r\nHost: 127.0.0.1\r\nX: " + long + "\r\n\r\n", 431},
		"too many header bytes":    {"GET /metrics HTTP/1.1\r\nHost: 127.0.0.1\r\n" + strings.Repeat("X-A: "+strings.Repeat("b", 1000)+"\r\n", 10) + "\r\n", 431},
		"too many header lines":    {"GET /metrics HTTP/1.1\r\nHost: 127.0.0.1\r\n" + strings.Repeat("X: y\r\n", 70) + "\r\n", 431},
		"request with a body":      {"POST /metrics HTTP/1.1\r\nHost: 127.0.0.1\r\nContent-Length: 5\r\n\r\nhello", 405},
		"chunked body":             {"GET /metrics HTTP/1.1\r\nHost: 127.0.0.1\r\nTransfer-Encoding: chunked\r\n\r\n5\r\nhello\r\n0\r\n\r\n", 200},
		"pipelined second ignored": {"GET /metrics HTTP/1.1\r\nHost: 127.0.0.1\r\n\r\nGET / HTTP/1.1\r\nHost: 127.0.0.1\r\n\r\n", 200},
	}
	for name, c := range cases {
		data := raw(t, addr, c.req)
		rec := parseResponse(t, data)
		if rec.status != c.want {
			t.Errorf("%s: status %d, want %d", name, rec.status, c.want)
		}
		if !rec.close {
			t.Errorf("%s: no Connection: close", name)
		}
		if n := bytes.Count(data, []byte("HTTP/1.1 ")); n != 1 {
			t.Errorf("%s: %d responses on one connection, want 1", name, n)
		}
	}
}

// A client that never finishes its request is cut off by the read deadline.
func TestExporter_ReadDeadline(t *testing.T) {
	old := readTimeout
	readTimeout = 200 * time.Millisecond
	t.Cleanup(func() { readTimeout = old })
	addr := start(t, New())

	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(10 * time.Second))
	io.WriteString(c, "GET /metrics HTTP/1.1\r\nHost: 127.0.0.1\r\n") // no blank line
	data, err := io.ReadAll(c)
	if err != nil || len(data) != 0 {
		t.Fatalf("slow client: %q, %v; want the connection closed without a response", data, err)
	}
}

// Connections beyond maxConns are closed at once; the endpoint recovers when
// the held connections go away.
func TestExporter_ConnectionCap(t *testing.T) {
	e := New()
	addr := start(t, e)
	var held []net.Conn
	for range maxConns {
		c, err := net.Dial("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, c)
		// An unfinished request keeps the connection busy until the read
		// deadline. The server accepts in arrival order, so these take
		// every slot before the extra connection below arrives.
		io.WriteString(c, "GET /metrics HTTP/1.1\r\n")
	}
	extra, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	extra.SetDeadline(time.Now().Add(10 * time.Second))
	io.WriteString(extra, "GET /metrics HTTP/1.1\r\nHost: 127.0.0.1\r\n\r\n")
	if data, _ := io.ReadAll(extra); len(data) != 0 {
		t.Fatalf("connection over the cap was served: %q", data)
	}
	extra.Close()

	for _, c := range held {
		c.Close()
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		c, err := net.Dial("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		c.SetDeadline(time.Now().Add(10 * time.Second))
		io.WriteString(c, "GET /metrics HTTP/1.1\r\nHost: 127.0.0.1\r\n\r\n")
		data, _ := io.ReadAll(c)
		c.Close()
		if len(data) > 0 {
			if rec := parseResponse(t, data); rec.status != 200 {
				t.Fatalf("after the held connections closed: %d", rec.status)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the endpoint did not recover after the held connections closed")
		}
	}
}

func TestServe_StopsWhenContextIsCancelled(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	e := New()
	e.Update(testSamples(), at)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, ln, e) }()

	resp, err := http.Get("http://" + ln.Addr().String() + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !bytes.Contains(body, []byte("ovp_cpu_usage")) {
		t.Fatalf("GET over TCP: %d %s", resp.StatusCode, body)
	}

	// An idle client connection must not hold up the shutdown.
	idle, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer idle.Close()

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Serve returned %v, want nil", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Serve did not return after the context was cancelled")
	}
	if _, err := net.Dial("tcp", ln.Addr().String()); err == nil {
		t.Fatal("the listener is still open after Serve returned")
	}
}

func TestExposed(t *testing.T) {
	cases := map[string]bool{
		"127.0.0.1:9101": false,
		"[::1]:9101":     false,
		"localhost:9101": false,
		":9101":          true,
		"0.0.0.0:9101":   true,
		"192.168.1.5:91": true,
		"example.com:91": true,
		"garbage":        true,
	}
	for addr, want := range cases {
		if got := Exposed(addr); got != want {
			t.Errorf("Exposed(%q) = %v, want %v", addr, got, want)
		}
	}
}

// fakeConn feeds a fixed request to serveConn and records the response.
type fakeConn struct {
	r *strings.Reader
	w bytes.Buffer
}

func (c *fakeConn) Read(p []byte) (int, error)  { return c.r.Read(p) }
func (c *fakeConn) Write(p []byte) (int, error) { return c.w.Write(p) }
func (c *fakeConn) Close() error                { return nil }
func (c *fakeConn) LocalAddr() net.Addr         { return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 9101} }
func (c *fakeConn) RemoteAddr() net.Addr {
	return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 40000}
}
func (c *fakeConn) SetDeadline(time.Time) error      { return nil }
func (c *fakeConn) SetReadDeadline(time.Time) error  { return nil }
func (c *fakeConn) SetWriteDeadline(time.Time) error { return nil }

// Whatever arrives, serveConn answers with at most one well-formed response
// and never panics.
func FuzzServeConn(f *testing.F) {
	for _, s := range []string{
		"GET /metrics HTTP/1.1\r\nHost: 127.0.0.1\r\n\r\n",
		"HEAD /metrics HTTP/1.0\r\nHost: localhost\r\n\r\n",
		"GET /metrics HTTP/1.1\r\nHost: evil.example\r\n\r\n",
		"POST / HTTP/1.1\r\nHost: [::1]:1\r\nContent-Length: 3\r\n\r\nabc",
		"GET /metrics HTTP/1.1\r\nHost: [\r\n\r\n",
		"GET /metrics HTTP/1.1\r\nHost: :\r\n\r\n",
		"\r\n", "", "\x00\xff\n\n", "GET", "GET / HTTP/1.1\r\n" + strings.Repeat("X: y\r\n", 65) + "\r\n",
	} {
		f.Add(s)
	}
	e := New()
	e.AllowHost("metrics.lan")
	e.Update(testSamples(), at)
	f.Fuzz(func(t *testing.T, in string) {
		c := &fakeConn{r: strings.NewReader(in)}
		e.serveConn(c)
		out := c.w.Bytes()
		if len(out) == 0 {
			return // the request never completed
		}
		end := bytes.Index(out, []byte("\r\n\r\n"))
		if end < 0 {
			t.Fatalf("%q: response without a header end: %q", in, out)
		}
		head, body := out[:end+4], out[end+4:]
		// Parsed as the answer to HEAD so that no body is read here.
		resp, err := http.ReadResponse(bufio.NewReader(bytes.NewReader(head)), &http.Request{Method: "HEAD"})
		if err != nil {
			t.Fatalf("%q: malformed response %q: %v", in, out, err)
		}
		if !resp.Close {
			t.Fatalf("%q: no Connection: close", in)
		}
		// Either no body (HEAD) or exactly Content-Length bytes: never a
		// second response or trailing bytes.
		if len(body) != 0 && int64(len(body)) != resp.ContentLength {
			t.Fatalf("%q: body of %d bytes, Content-Length %d", in, len(body), resp.ContentLength)
		}
		if resp.StatusCode == 200 {
			if _, err := promtext.Parse(bytes.NewReader(body)); err != nil {
				t.Fatalf("%q: 200 with an invalid exposition: %v", in, err)
			}
		} else if bytes.Contains(body, []byte("ovp_")) {
			t.Fatalf("%q: %d response leaks metrics", in, resp.StatusCode)
		}
	})
}

// Exactly maxHeaders header lines are accepted, Host included.
func TestExporter_HeaderLineCap(t *testing.T) {
	addr := start(t, New())
	req := func(n int) string {
		return "GET /metrics HTTP/1.1\r\nHost: 127.0.0.1\r\n" + strings.Repeat("X: y\r\n", n-1) + "\r\n"
	}
	if rec := parseResponse(t, raw(t, addr, req(maxHeaders))); rec.status != 200 {
		t.Errorf("%d header lines: %d, want 200", maxHeaders, rec.status)
	}
	if rec := parseResponse(t, raw(t, addr, req(maxHeaders+1))); rec.status != 431 {
		t.Errorf("%d header lines: %d, want 431", maxHeaders+1, rec.status)
	}
}

// syncBuffer is a bytes.Buffer safe for a logger and a test to share.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}
func (b *syncBuffer) String() string { b.mu.Lock(); defer b.mu.Unlock(); return b.b.String() }

// A panic while serving one connection is logged at error level, and the
// endpoint keeps serving.
func TestServe_LogsAPanic(t *testing.T) {
	old := serveConn
	t.Cleanup(func() { serveConn = old })
	var calls sync.Mutex
	first := true
	serveConn = func(e *Exporter, c net.Conn) {
		calls.Lock()
		boom := first
		first = false
		calls.Unlock()
		if boom {
			panic("boom in handler")
		}
		old(e, c)
	}
	var logs syncBuffer
	e := New()
	e.Log = slog.New(slog.NewTextHandler(&logs, nil))
	addr := start(t, e)

	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	c.SetDeadline(time.Now().Add(10 * time.Second))
	io.WriteString(c, "GET /metrics HTTP/1.1\r\nHost: 127.0.0.1\r\n\r\n")
	// The handler never read the request, so the close may arrive as a reset.
	if data, _ := io.ReadAll(c); len(data) != 0 {
		t.Fatalf("panicking handler answered: %q", data)
	}
	c.Close()
	// The connection was closed after the deferred log call ran.
	if out := logs.String(); !strings.Contains(out, "level=ERROR") || !strings.Contains(out, "boom in handler") {
		t.Fatalf("panic not logged at error level: %q", out)
	}
	if rec := do(t, addr, "GET", "/metrics", "127.0.0.1"); rec.status != 200 {
		t.Fatalf("after a panic: %d, want 200", rec.status)
	}
}

const wantRefusal = "Host not allowed: scrape by IP, localhost, the machine hostname, or the host in metrics_listen\n"

// A refused Host says how to scrape instead.
func TestExporter_HostRefusalMessage(t *testing.T) {
	addr := start(t, New())
	rec := do(t, addr, "GET", "/metrics", "evil.example")
	if rec.status != 403 || rec.body != wantRefusal {
		t.Fatalf("foreign Host: %d %q, want 403 %q", rec.status, rec.body, wantRefusal)
	}
}

// With an exposed bind Prometheus scrapes by the machine's name: the full
// hostname and its first label pass, other names still do not.
func TestExporter_MachineHostname(t *testing.T) {
	e := New()
	e.AllowMachineHostname("Agent1.Example.LAN.")
	e.Update(testSamples(), at)
	addr := start(t, e)
	for host, want := range map[string]int{
		"agent1:9101":             200,
		"AGENT1":                  200,
		"agent1.":                 200,
		"agent1.example.lan:9101": 200,
		"Agent1.Example.Lan.":     200,
		"example.lan":             403,
		"agent1.evil.com":         403,
		"agent1.example.lan.evil": 403,
		"evil.example:9101":       403,
	} {
		if rec := do(t, addr, "GET", "/metrics", host); rec.status != want {
			t.Errorf("Host %q: %d, want %d", host, rec.status, want)
		}
	}
}

// Serve returns only once the listener is closed. The close runs on the
// context's AfterFunc goroutine, so Serve has to wait for it; without that a
// connection could still complete in the kernel backlog after Serve returned
// (seen on macOS CI). Repeated, because the window is small.
func TestServe_ListenerIsClosedWhenServeReturns(t *testing.T) {
	for i := range 200 {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- Serve(ctx, ln, New()) }()
		cancel()
		if err := <-done; err != nil {
			t.Fatalf("round %d: Serve returned %v", i, err)
		}
		if c, err := net.Dial("tcp", ln.Addr().String()); err == nil {
			c.Close()
			t.Fatalf("round %d: the listener is still open after Serve returned", i)
		}
	}
}
