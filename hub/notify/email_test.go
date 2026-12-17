package notify

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type smtpCapture struct {
	Auth string
	From string
	To   []string
	Data string
	Cmds []string // every command line received
}

// fakeSMTP speaks just enough SMTP for one message and reports what it received.
// Its listener, connection and goroutine are all torn down by t.Cleanup.
func fakeSMTP(t *testing.T) (host string, port int, got <-chan smtpCapture) {
	t.Helper()
	return fakeSMTPMode(t, "")
}

// fakeSMTPMode: "dropquit" closes the connection instead of answering QUIT;
// "stall" accepts the connection and never says anything. The capture is
// delivered when the session ends, however it ends.
func fakeSMTPMode(t *testing.T, mode string) (host string, port int, got <-chan smtpCapture) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ch := make(chan smtpCapture, 1)
	var (
		mu   sync.Mutex
		conn net.Conn
	)
	done := make(chan struct{})
	t.Cleanup(func() {
		_ = ln.Close()
		mu.Lock()
		if conn != nil {
			_ = conn.Close()
		}
		mu.Unlock()
		<-done
	})
	go func() {
		defer close(done)
		c0, err := ln.Accept()
		if err != nil {
			return
		}
		mu.Lock()
		conn = c0
		mu.Unlock()
		defer c0.Close()
		var c smtpCapture
		defer func() { ch <- c }()
		if mode == "stall" {
			_, _ = io.Copy(io.Discard, c0) // until the client or cleanup closes it
			return
		}
		r := bufio.NewReader(c0)
		say := func(s string) { fmt.Fprintf(c0, "%s\r\n", s) }
		between := func(s string) string { return s[strings.IndexByte(s, '<')+1 : strings.IndexByte(s, '>')] }
		say("220 fake ESMTP")
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimRight(line, "\r\n")
			c.Cmds = append(c.Cmds, line)
			switch {
			case strings.HasPrefix(line, "EHLO"):
				say("250-fake")
				say("250 AUTH PLAIN")
			case strings.HasPrefix(line, "AUTH PLAIN "):
				c.Auth = strings.TrimPrefix(line, "AUTH PLAIN ")
				say("235 ok")
			case strings.HasPrefix(line, "MAIL FROM:"):
				c.From = between(line)
				say("250 ok")
			case strings.HasPrefix(line, "RCPT TO:"):
				c.To = append(c.To, between(line))
				say("250 ok")
			case line == "DATA":
				say("354 go ahead")
				var sb strings.Builder
				for {
					l, err := r.ReadString('\n')
					if err != nil {
						return
					}
					if l == ".\r\n" {
						break
					}
					sb.WriteString(l)
				}
				c.Data = sb.String()
				say("250 queued")
			case line == "QUIT":
				if mode != "dropquit" {
					say("221 bye")
				}
				return
			default:
				say("500 unknown command")
			}
		}
	}()
	addr := ln.Addr().(*net.TCPAddr)
	return "127.0.0.1", addr.Port, ch
}

func TestEmailSend(t *testing.T) {
	old := emailMessageID
	emailMessageID = func(string) string { return "<0123456789abcdef0123456789abcdef@example.com>" }
	t.Cleanup(func() { emailMessageID = old })
	ch := mustChannel(t, "email")
	host, port, got := fakeSMTP(t)
	cfg := json.RawMessage(`{"host":"` + host + `","port":` + strconv.Itoa(port) +
		`,"username":"user","password":"pass","from":"OmniViewPlus <ovp@example.com>","to":["a@example.com","Bob <b@example.com>"],"tls":"none"}`)
	if err := ch.Validate(cfg); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if err := ch.Send(context.Background(), cfg, sampleMsg); err != nil {
		t.Fatalf("send: %v", err)
	}
	c := recv(t, got)
	if c.Auth != "AHVzZXIAcGFzcw==" { // base64("\x00user\x00pass")
		t.Errorf("auth = %q", c.Auth)
	}
	if c.From != "ovp@example.com" || !reflect.DeepEqual(c.To, []string{"a@example.com", "b@example.com"}) {
		t.Errorf("envelope: from=%q to=%v", c.From, c.To)
	}
	wantData := "From: \"OmniViewPlus\" <ovp@example.com>\r\n" +
		"To: <a@example.com>, \"Bob\" <b@example.com>\r\n" +
		"Subject: [CRITICAL] Device offline: web-1\r\n" +
		"Date: Fri, 15 Jan 2027 08:00:00 +0000\r\n" +
		"Message-ID: <0123456789abcdef0123456789abcdef@example.com>\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n" +
		"Content-Transfer-Encoding: quoted-printable\r\n" +
		"\r\n" +
		"[CRITICAL] Device offline: web-1\r\n" +
		"No report for 95s (threshold 90s)\r\n" +
		"Device: web-1\r\n" +
		"Time: 2027-01-15 08:00:00 UTC\r\n" +
		"https://mon.example.com/devices/12\r\n"
	if c.Data != wantData {
		t.Errorf("data:\n got %q\nwant %q", c.Data, wantData)
	}
}

func TestEmailEncodesNonASCII(t *testing.T) {
	msg := sampleMsg
	msg.Title = "磁盘将满: web-1\r\nBcc: evil@example.com"
	raw := string(buildEmail(emailConfig{From: "ovp@example.com", To: []string{"a@example.com"}}, msg))
	head, _, _ := strings.Cut(raw, "\r\n\r\n")
	if strings.Contains(head, "\r\nBcc:") {
		t.Fatalf("header injection through the subject:\n%s", head)
	}
	if !strings.Contains(head, "Subject: =?utf-8?q?") {
		t.Fatalf("subject not Q-encoded:\n%s", head)
	}
}

func TestEmailStartTLSRequired(t *testing.T) {
	ch := mustChannel(t, "email")
	host, port, got := fakeSMTP(t) // does not offer STARTTLS
	cfg := json.RawMessage(`{"host":"` + host + `","port":` + strconv.Itoa(port) + `,"from":"ovp@example.com","to":["a@example.com"]}`)
	err := ch.Send(context.Background(), cfg, sampleMsg)
	if err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Fatalf("expected a STARTTLS error, got %v", err)
	}
	c := recv(t, got) // delivered when the client hangs up
	for _, cmd := range c.Cmds {
		for _, p := range []string{"AUTH", "MAIL", "RCPT", "DATA"} {
			if strings.HasPrefix(cmd, p) {
				t.Errorf("command %q reached the server without TLS", cmd)
			}
		}
	}
}

func TestEmailValidate(t *testing.T) {
	ch := mustChannel(t, "email")
	good := `{"host":"smtp.example.com","port":587,"username":"u","password":"p","from":"ovp@example.com","to":["a@example.com"],"tls":"starttls"}`
	if err := ch.Validate(json.RawMessage(good)); err != nil {
		t.Fatalf("good config rejected: %v", err)
	}
	// In order: no host, bad port, bad from, no recipients, header injection, bad tls mode.
	bad := []string{
		`{"port":587,"from":"ovp@example.com","to":["a@example.com"]}`,
		`{"host":"h","port":0,"from":"ovp@example.com","to":["a@example.com"]}`,
		`{"host":"h","port":25,"from":"not an address","to":["a@example.com"]}`,
		`{"host":"h","port":25,"from":"ovp@example.com","to":[]}`,
		`{"host":"h","port":25,"from":"ovp@example.com","to":["a@example.com\r\nBcc: x@example.com"]}`,
		`{"host":"h","port":25,"from":"ovp@example.com","to":["a@example.com"],"tls":"ssl"}`,
	}
	for _, b := range bad {
		if err := ch.Validate(json.RawMessage(b)); err == nil {
			t.Errorf("accepted config %s", b)
		}
	}
}

func TestEmailErrorIsBoundedAndHidesCredentials(t *testing.T) {
	c := emailConfig{Username: "alice", Password: "s3cret"}
	long := strings.Repeat("x", 1000)
	err := smtpFail(context.Background(), c, "auth", fmt.Errorf("535 bad creds s3cret alice\r\nInjected: %s", long))
	s := err.Error()
	if strings.ContainsAny(s, "\r\n") || len(s) > 300 {
		t.Errorf("error not one bounded line: %q", s)
	}
	if strings.Contains(s, "s3cret") || strings.Contains(s, "alice") {
		t.Errorf("credentials leaked: %q", s)
	}
}

func TestAllChannelTypesRegistered(t *testing.T) {
	for _, typ := range []string{"bark", "dingtalk", "email", "feishu", "ntfy", "telegram", "webhook", "wecom"} {
		if _, ok := Get(typ); !ok {
			t.Errorf("channel type %q is not registered", typ)
		}
	}
}

func TestEmailRejectsCommentInjection(t *testing.T) {
	ch := mustChannel(t, "email")
	inj := "a@example.com (x\r\nBcc: y@z.com)"
	// json.Marshal escapes CR/LF, so they reach parseAddr as real characters.
	mk := func(from, to string) json.RawMessage {
		raw, err := json.Marshal(map[string]any{"host": "h", "port": 25, "from": from, "to": []string{to}})
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	for name, cfg := range map[string]json.RawMessage{
		"from": mk(inj, "a@example.com"),
		"to":   mk("ovp@example.com", inj),
	} {
		err := ch.Validate(cfg)
		if err == nil {
			t.Errorf("%s: accepted %s", name, cfg)
			continue
		}
		if strings.Contains(err.Error(), "invalid config") {
			t.Errorf("%s: rejected before reaching the address check: %v", name, err)
		}
	}
}

func TestEmailEncodesDisplayName(t *testing.T) {
	raw := string(buildEmail(emailConfig{From: "监控 <ovp@example.com>", To: []string{"a@example.com"}}, sampleMsg))
	head, _, _ := strings.Cut(raw, "\r\n\r\n")
	if !strings.Contains(head, "From: =?utf-8?") || !strings.Contains(head, "<ovp@example.com>") {
		t.Fatalf("display name not RFC 2047 encoded:\n%s", head)
	}
}

func TestEmailQuitFailureAfterDataIsSuccess(t *testing.T) {
	ch := mustChannel(t, "email")
	host, port, got := fakeSMTPMode(t, "dropquit")
	cfg := json.RawMessage(`{"host":"` + host + `","port":` + strconv.Itoa(port) + `,"from":"ovp@example.com","to":["a@example.com"],"tls":"none"}`)
	if err := ch.Send(context.Background(), cfg, sampleMsg); err != nil {
		t.Fatalf("send failed after the server accepted DATA: %v", err)
	}
	if c := recv(t, got); c.Data == "" {
		t.Error("server never received the message")
	}
}

func TestEmailDeadlineSentinel(t *testing.T) {
	ch := mustChannel(t, "email")
	host, port, _ := fakeSMTPMode(t, "stall")
	cfg := json.RawMessage(`{"host":"` + host + `","port":` + strconv.Itoa(port) + `,"from":"ovp@example.com","to":["a@example.com"],"tls":"none"}`)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	err := ch.Send(ctx, cfg, sampleMsg)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want context.DeadlineExceeded, got %v", err)
	}
}
