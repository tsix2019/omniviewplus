// Package metricsexport serves the agent's optional local Prometheus endpoint.
// It is off unless OVP_METRICS_LISTEN is set.
//
// The endpoint answers with a small HTTP/1.1 responder of its own instead of
// net/http's server, which would push the agent binary over its size limits
// (decision D26). It reads one request with bounded line and header sizes
// under a deadline, answers GET and HEAD /metrics, and closes the connection.
package metricsexport

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/agent/collector"
	"github.com/tsix2019/omniviewplus/internal/promtext"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

// Limits of the responder.
const (
	maxLine        = 4096 // request line or one header line, line end included
	maxHeaderBytes = 8192 // request line plus all header lines
	maxHeaders     = 64   // header lines
	maxConns       = 8    // connections served at once; more are closed at once
	maxDrain       = 64 << 10
)

// Deadlines of one connection; variables so that tests can shorten them.
// They are wall-clock socket deadlines, which only exist in real time.
var (
	readTimeout  = 5 * time.Second  // to receive the whole request header
	writeTimeout = 10 * time.Second // to send the response
	drainTimeout = time.Second      // to let the client read the response before the close
)

// Exporter holds the samples of the most recent collection.
type Exporter struct {
	mu      sync.RWMutex
	samples []collector.Sample
	atMS    int64
	hosts   []string // host names accepted in the Host header besides localhost

	// Log receives errors of the endpoint; nil means slog.Default(). Set it
	// before Serve.
	Log *slog.Logger
}

// New returns an empty Exporter.
func New() *Exporter { return &Exporter{} }

// AllowHost accepts name in the Host header of requests. Without it only IP
// literals and localhost are accepted. Call it before Serve with the host of
// the listen address when that is a name.
func (e *Exporter) AllowHost(name string) {
	if name = normalizeHost(name); name != "" {
		e.hosts = append(e.hosts, name)
	}
}

// AllowMachineHostname accepts this machine's hostname in the Host header,
// both in full and as its first label ("agent1" for "agent1.example.lan").
// Call it before Serve when the endpoint is bound beyond loopback, where
// Prometheus scrapes by name. DNS rebinding stays blocked: the browser of a
// rebinding page sends the attacker's own name.
func (e *Exporter) AllowMachineHostname(hostname string) {
	full := normalizeHost(hostname)
	if full == "" || net.ParseIP(full) != nil {
		return
	}
	e.AllowHost(full)
	if first, _, ok := strings.Cut(full, "."); ok {
		e.AllowHost(first)
	}
}

// hostRefusal is the body of the 403 answer to a foreign Host header.
const hostRefusal = "Host not allowed: scrape by IP, localhost, the machine hostname, or the host in metrics_listen\n"

// Update replaces the exported samples with a copy of the latest collection.
func (e *Exporter) Update(samples []collector.Sample, at time.Time) {
	cp := make([]collector.Sample, len(samples))
	copy(cp, samples)
	e.mu.Lock()
	e.samples, e.atMS = cp, at.UnixMilli()
	e.mu.Unlock()
}

// Write renders samples as text exposition, one family per metric.
// Per-client router traffic (client.*) is never exported: its labels are the
// MAC addresses of LAN devices, and the endpoint has no authentication.
func Write(w io.Writer, samples []collector.Sample, atMS int64) error {
	type item struct {
		name string
		s    collector.Sample
	}
	items := make([]item, 0, len(samples))
	for _, s := range samples {
		if metrics.IsClient(s.Metric) {
			continue
		}
		items = append(items, item{name: promtext.MetricName(s.Metric), s: s})
	}
	// Stable: among duplicates of one series the first collected sample is kept.
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].name != items[j].name {
			return items[i].name < items[j].name
		}
		return items[i].s.Label < items[j].s.Label
	})
	pw := promtext.NewWriter(w)
	prevName, prevLabel := "", ""
	for i, it := range items {
		if i == 0 || it.name != prevName {
			pw.Family(it.name, promtext.TypeFor(it.s.Metric), "OmniViewPlus metric "+it.s.Metric)
		} else if it.s.Label == prevLabel {
			continue
		}
		prevName, prevLabel = it.name, it.s.Label
		pw.Sample(it.name, []promtext.Label{{Name: "label", Value: it.s.Label}}, it.s.Value, atMS)
	}
	return pw.Flush()
}

// Serve serves e on ln until ctx is cancelled, then closes ln and every open
// connection, waits for the connection handlers and returns nil. It returns
// an error only when ln fails for another reason.
func Serve(ctx context.Context, ln net.Listener, e *Exporter) error {
	defer ln.Close()
	var (
		mu    sync.Mutex
		conns = map[net.Conn]struct{}{}
		wg    sync.WaitGroup
	)
	closed := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(closed)
		ln.Close()
		mu.Lock()
		for c := range conns {
			c.Close()
		}
		mu.Unlock()
	})
	// Return only once the listener is closed. ln.Close wakes Accept before
	// it drops its own reference to the socket, so Accept can return while
	// the socket still completes handshakes; the deferred ln.Close above
	// then returns at once without waiting.
	defer func() {
		if !stop() {
			<-closed
		}
	}()

	backoff := time.Duration(0)
	for {
		c, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				wg.Wait()
				return nil
			}
			if errors.Is(err, net.ErrClosed) {
				wg.Wait()
				return err
			}
			// For example too many open files: retry after a pause, as
			// net/http does.
			backoff = min(max(2*backoff, 5*time.Millisecond), time.Second)
			t := time.NewTimer(backoff)
			select {
			case <-ctx.Done():
				t.Stop()
			case <-t.C:
			}
			continue
		}
		backoff = 0

		mu.Lock()
		full := len(conns) >= maxConns || ctx.Err() != nil
		if !full {
			conns[c] = struct{}{}
		}
		mu.Unlock()
		if full {
			c.Close()
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() {
				mu.Lock()
				delete(conns, c)
				mu.Unlock()
				c.Close()
			}()
			// A bad request must never take the agent down, but a panic
			// is a bug and is reported.
			defer func() {
				if v := recover(); v != nil {
					log := e.Log
					if log == nil {
						log = slog.Default()
					}
					log.Error("local /metrics endpoint: panic while serving a request",
						"panic", v, "remote", c.RemoteAddr().String(), "stack", string(debug.Stack()))
				}
			}()
			serveConn(e, c)
		}()
	}
}

// serveConn serves one connection; a variable so that tests can make it panic.
var serveConn = (*Exporter).serveConn

// request is what the responder needs from a request header.
type request struct {
	method, target, host string
	hostSeen             bool
}

// serveConn reads one request from c, answers it and closes the write side.
// A connection that ends or times out before a complete request header gets
// no answer.
func (e *Exporter) serveConn(c net.Conn) {
	_ = c.SetReadDeadline(time.Now().Add(readTimeout))
	br := bufio.NewReaderSize(c, maxLine)
	req, status, err := readRequest(br)
	if err != nil {
		return
	}
	if status == 0 {
		status = e.route(req)
	}

	var body []byte
	ctype := "text/plain; charset=utf-8"
	if status == 200 {
		e.mu.RLock()
		samples, atMS := e.samples, e.atMS // replaced, never modified
		e.mu.RUnlock()
		var b bytes.Buffer
		_ = Write(&b, samples, atMS)
		body, ctype = b.Bytes(), promtext.ContentType
	} else if status == 403 {
		body = []byte(hostRefusal)
	} else {
		body = []byte(statusText(status) + "\n")
	}

	var w bytes.Buffer
	w.Grow(160 + len(body))
	w.WriteString("HTTP/1.1 ")
	w.WriteString(strconv.Itoa(status))
	w.WriteByte(' ')
	w.WriteString(statusText(status))
	w.WriteString("\r\nContent-Type: ")
	w.WriteString(ctype)
	w.WriteString("\r\nContent-Length: ")
	w.WriteString(strconv.Itoa(len(body)))
	if status == 405 {
		w.WriteString("\r\nAllow: GET, HEAD")
	}
	w.WriteString("\r\nX-Content-Type-Options: nosniff\r\nConnection: close\r\n\r\n")
	if req.method != "HEAD" {
		w.Write(body)
	}
	_ = c.SetWriteDeadline(time.Now().Add(writeTimeout))
	if _, err := c.Write(w.Bytes()); err != nil {
		return
	}

	// Half-close, then read and discard what the client still sends for a
	// moment. Closing with unread input makes TCP send a reset, which can
	// destroy the response before the client has read it.
	if cw, ok := c.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
		_ = c.SetReadDeadline(time.Now().Add(drainTimeout))
		_, _ = io.CopyN(io.Discard, br, maxDrain)
	}
}

// route picks the status of a well-formed request. The Host check comes
// first, so a page that reached the endpoint through DNS rebinding learns
// nothing about it.
func (e *Exporter) route(r request) int {
	switch {
	case !r.hostSeen || r.host == "":
		return 400
	case !e.hostAllowed(r.host):
		return 403
	}
	path, _, _ := strings.Cut(r.target, "?")
	switch {
	case path != "/metrics":
		return 404
	case r.method != "GET" && r.method != "HEAD":
		return 405
	}
	return 200
}

// readRequest reads the request line and the header. err is set when the
// connection ended or failed before the header was complete; status is set
// (non-zero) when the request is malformed or too large.
func readRequest(br *bufio.Reader) (r request, status int, err error) {
	total := 0
	readLine := func(tooLong int) (string, int, error) {
		b, err := br.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			return "", tooLong, nil
		}
		if err != nil {
			return "", 0, err
		}
		if total += len(b); total > maxHeaderBytes {
			return "", 431, nil
		}
		b = b[:len(b)-1]
		if n := len(b); n > 0 && b[n-1] == '\r' {
			b = b[:n-1]
		}
		return string(b), 0, nil
	}

	line, status, err := readLine(414)
	if err != nil || status != 0 {
		return r, status, err
	}
	method, rest, ok1 := strings.Cut(line, " ")
	target, version, ok2 := strings.Cut(rest, " ")
	if !ok1 || !ok2 || !isToken(method) || target == "" || strings.ContainsAny(target, " \t\x00") ||
		(version != "HTTP/1.1" && version != "HTTP/1.0") {
		status = 400
	}
	r.method, r.target = method, target

	for n := 0; ; n++ {
		h, hs, err := readLine(431)
		if err != nil || hs != 0 {
			return r, hs, err
		}
		if h == "" {
			break
		}
		if n == maxHeaders {
			return r, 431, nil // header line maxHeaders+1
		}
		if status != 0 {
			continue // read to the end of the header, then answer 400
		}
		name, value, ok := strings.Cut(h, ":")
		if !ok || !isToken(name) {
			status = 400 // also covers folded lines and spaces before the colon
			continue
		}
		if strings.EqualFold(name, "host") {
			if r.hostSeen {
				status = 400
				continue
			}
			r.hostSeen, r.host = true, strings.Trim(value, " \t")
		}
	}
	return r, status, nil
}

// hostAllowed reports whether a Host header value names this endpoint: an IP
// literal, localhost, or a name given to AllowHost. A port is ignored.
func (e *Exporter) hostAllowed(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	} else if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
	}
	if net.ParseIP(host) != nil {
		return true
	}
	host = normalizeHost(host)
	if host == "localhost" {
		return true
	}
	for _, h := range e.hosts {
		if host == h {
			return true
		}
	}
	return false
}

func normalizeHost(h string) string { return strings.TrimSuffix(strings.ToLower(h), ".") }

// isToken reports whether s is a non-empty HTTP token (RFC 9110 5.6.2).
func isToken(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			continue
		}
		if !strings.ContainsRune("!#$%&'*+-.^_`|~", rune(c)) {
			return false
		}
	}
	return true
}

func statusText(code int) string {
	switch code {
	case 200:
		return "OK"
	case 400:
		return "Bad Request"
	case 403:
		return "Forbidden"
	case 404:
		return "Not Found"
	case 405:
		return "Method Not Allowed"
	case 414:
		return "URI Too Long"
	case 431:
		return "Request Header Fields Too Large"
	}
	return "Error"
}

// Exposed reports whether addr accepts connections from other hosts.
func Exposed(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return true
	}
	if host == "localhost" {
		return false
	}
	ip := net.ParseIP(host)
	return ip == nil || !ip.IsLoopback()
}
