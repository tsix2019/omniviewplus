package notify

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"os"
	"strconv"
	"strings"
	"time"
)

// Email over SMTP, using only net/smtp.
type email struct{}

type emailConfig struct {
	Host     string   `json:"host"`
	Port     int      `json:"port"`
	Username string   `json:"username"`
	Password string   `json:"password"`
	From     string   `json:"from"`
	To       []string `json:"to"`
	TLS      string   `json:"tls"` // starttls (default) | tls | none
}

func init() { Register(email{}) }

func (email) Type() string { return "email" }

func parseEmailConfig(raw json.RawMessage) (emailConfig, error) {
	var c emailConfig
	if err := decodeConfig(raw, &c); err != nil {
		return c, err
	}
	if c.TLS == "" {
		c.TLS = "starttls"
	}
	if c.Host == "" || strings.ContainsAny(c.Host, " \r\n") {
		return c, errors.New("host is required")
	}
	if c.Port < 1 || c.Port > 65535 {
		return c, errors.New("port must be between 1 and 65535")
	}
	if _, err := parseAddr(c.From); err != nil {
		return c, errors.New("from is not a valid address")
	}
	if len(c.To) == 0 {
		return c, errors.New("to needs at least one address")
	}
	for _, to := range c.To {
		if _, err := parseAddr(to); err != nil {
			return c, fmt.Errorf("to: %q is not a valid address", cleanErrMsg(to))
		}
	}
	switch c.TLS {
	case "starttls", "tls", "none":
	default:
		return c, errors.New("tls must be starttls, tls or none")
	}
	return c, nil
}

// parseAddr is mail.ParseAddress plus a ban on control characters: the parser
// accepts CR/LF inside a parenthesised comment, which would inject headers.
func parseAddr(s string) (*mail.Address, error) {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return nil, errors.New("control character in address")
		}
	}
	return mail.ParseAddress(s)
}

// headerAddr renders an address for a header from the parsed form, so comments
// are dropped and non-ASCII display names are RFC 2047 encoded.
func headerAddr(s string) string {
	a, err := parseAddr(s)
	if err != nil {
		return "" // unreachable for validated configs
	}
	return a.String()
}

func (email) Validate(raw json.RawMessage) error {
	_, err := parseEmailConfig(raw)
	return err
}

// emailMessageID returns a new Message-ID (RFC 5322 section 3.6.4): 128
// random bits at the domain of the From address. Tests replace it.
var emailMessageID = func(from string) string {
	var r [16]byte
	_, _ = rand.Read(r[:])
	return "<" + hex.EncodeToString(r[:]) + "@" + messageIDDomain(from) + ">"
}

// messageIDDomain is the domain of the From address when it is a plain host
// name, else "omniviewplus.invalid" (RFC 2606), so that nothing from the
// configuration can break the header.
func messageIDDomain(from string) string {
	const fallback = "omniviewplus.invalid"
	a, err := parseAddr(from)
	if err != nil {
		return fallback
	}
	i := strings.LastIndexByte(a.Address, '@')
	if i < 0 {
		return fallback
	}
	d := a.Address[i+1:]
	if d == "" || strings.Trim(d, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789.-") != "" {
		return fallback
	}
	return d
}

// emailBoundary draws a random multipart boundary; tests replace it.
var emailBoundary = func() string { return multipart.NewWriter(io.Discard).Boundary() }

// qpEncode is s in quoted-printable text mode: line breaks become CRLF and no
// line is longer than 76 characters.
func qpEncode(s string) []byte {
	var b bytes.Buffer
	qp := quotedprintable.NewWriter(&b)
	_, _ = qp.Write([]byte(s))
	_ = qp.Close()
	return b.Bytes()
}

// buildEmail renders the RFC 5322 message with CRLF line endings. A message
// with HTML (reports) becomes multipart/alternative: the plain text first,
// then the HTML, so that clients without HTML support show the text. The
// HTML only ever travels in its own text/html part; without it the message
// is exactly the plain-text one.
func buildEmail(c emailConfig, msg Message) []byte {
	var b bytes.Buffer
	header := func(k, v string) { b.WriteString(k + ": " + v + "\r\n") }
	subject := strings.NewReplacer("\r", " ", "\n", " ").Replace(msg.Subject())
	to := make([]string, len(c.To))
	for i, t := range c.To {
		to[i] = headerAddr(t)
	}
	header("From", headerAddr(c.From))
	header("To", strings.Join(to, ", "))
	header("Subject", mime.QEncoding.Encode("utf-8", subject))
	header("Date", msg.At.UTC().Format(time.RFC1123Z))
	header("Message-ID", emailMessageID(c.From))
	header("MIME-Version", "1.0")
	if msg.HTML == "" {
		header("Content-Type", "text/plain; charset=utf-8")
		header("Content-Transfer-Encoding", "quoted-printable")
		b.WriteString("\r\n")
		qp := quotedprintable.NewWriter(&b)
		_, _ = qp.Write([]byte(msg.Text()))
		_ = qp.Close()
		b.WriteString("\r\n")
		return b.Bytes()
	}

	parts := []struct {
		contentType string
		body        []byte
	}{
		{"text/plain; charset=utf-8", qpEncode(msg.Text())},
		{"text/html; charset=utf-8", qpEncode(msg.HTML)},
	}
	// A boundary that occurs in an encoded part could end that part early:
	// draw again until it occurs in neither (a clash of the random one is
	// practically impossible, but the content is not ours to trust).
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for {
		bd := []byte(emailBoundary())
		if !bytes.Contains(parts[0].body, bd) && !bytes.Contains(parts[1].body, bd) && mw.SetBoundary(string(bd)) == nil {
			break
		}
	}
	header("Content-Type", mime.FormatMediaType("multipart/alternative", map[string]string{"boundary": mw.Boundary()}))
	b.WriteString("\r\n")
	for _, p := range parts {
		w, _ := mw.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {p.contentType},
			"Content-Transfer-Encoding": {"quoted-printable"},
		})
		_, _ = w.Write(p.body)
	}
	_ = mw.Close()
	b.Write(body.Bytes())
	return b.Bytes()
}

// smtpFail builds a one-line, bounded error for a failed SMTP step. Server reply
// text is untrusted (it may echo the AUTH exchange), so the credentials are masked
// and the text is cleaned and cut down by vendorErrMsg. Only the context sentinels stay
// reachable through errors.Is.
func smtpFail(ctx context.Context, c emailConfig, step string, err error) error {
	// Cleaned first, then scrubbed: a credential split by a control
	// character is reassembled before the scrub.
	e := &scrubbedError{msg: "email: " + step + ": " + vendorErrMsg(err.Error(), "", c.Password, c.Username)}
	// A deadline or cancel surfaces from the connection as os.ErrDeadlineExceeded
	// or net.ErrClosed, so the context itself is the authority.
	var ne net.Error
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded), errors.Is(err, context.DeadlineExceeded),
		errors.Is(err, os.ErrDeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		e.wrap = context.DeadlineExceeded
	case errors.Is(ctx.Err(), context.Canceled), errors.Is(err, context.Canceled):
		e.wrap = context.Canceled
	}
	return e
}

func (email) Send(ctx context.Context, raw json.RawMessage, msg Message) error {
	c, err := parseEmailConfig(raw)
	if err != nil {
		return err
	}
	var dialer net.Dialer
	rawConn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(c.Host, strconv.Itoa(c.Port)))
	if err != nil {
		return smtpFail(ctx, c, "connect", err)
	}
	defer rawConn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = rawConn.SetDeadline(deadline)
	}
	// Cancellation without a deadline must also interrupt a blocked session.
	defer context.AfterFunc(ctx, func() { _ = rawConn.Close() })()
	var conn net.Conn = rawConn
	tlsConfig := &tls.Config{ServerName: c.Host, MinVersion: tls.VersionTLS12}
	if c.TLS == "tls" {
		conn = tls.Client(rawConn, tlsConfig)
	}
	client, err := smtp.NewClient(conn, c.Host)
	if err != nil {
		return smtpFail(ctx, c, "greeting", err)
	}
	defer client.Close()
	if c.TLS == "starttls" {
		if ok, _ := client.Extension("STARTTLS"); !ok {
			return errors.New("email: server does not offer STARTTLS")
		}
		if err := client.StartTLS(tlsConfig); err != nil {
			return smtpFail(ctx, c, "starttls", err)
		}
	}
	if c.Username != "" {
		if err := client.Auth(smtp.PlainAuth("", c.Username, c.Password, c.Host)); err != nil {
			return smtpFail(ctx, c, "auth", err)
		}
	}
	from, _ := parseAddr(c.From)
	if err := client.Mail(from.Address); err != nil {
		return smtpFail(ctx, c, "mail from", err)
	}
	for _, to := range c.To {
		addr, _ := parseAddr(to)
		if err := client.Rcpt(addr.Address); err != nil {
			return smtpFail(ctx, c, "rcpt to", err)
		}
	}
	w, err := client.Data()
	if err != nil {
		return smtpFail(ctx, c, "data", err)
	}
	if _, err := w.Write(buildEmail(c, msg)); err != nil {
		return smtpFail(ctx, c, "write", err)
	}
	if err := w.Close(); err != nil {
		return smtpFail(ctx, c, "data end", err)
	}
	// The server has accepted the message. A failing QUIT must not turn this into
	// an error, or the caller would retry and deliver a duplicate.
	_ = client.Quit()
	return nil
}
