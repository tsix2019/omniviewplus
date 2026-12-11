package probe

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

func init() {
	executors["dns"] = (*Runner).runDNS
}

// runDNS looks up the records of one type for the target name. The name is
// data sent to a resolver, not a connection target, so it is not checked
// against the allowlist. Without dns_server the system resolver answers
// (spec 5.1); with it, the server is the connection target: its address is
// resolved and checked by the guard, and queries go to a checked address
// only.
//
// Even with dns_server, A and AAAA lookups are answered from the hosts file
// (/etc/hosts, %SystemRoot%\System32\drivers\etc\hosts) first when it
// lists the name: the Go resolver reads it before asking any server. The
// other record types always come from the server.
func (r *Runner) runDNS(ctx context.Context, spec *ovpv1.ProbeSpec) Result {
	name := strings.TrimSuffix(strings.TrimSpace(spec.GetTarget()), ".")
	if name == "" {
		return Result{Detail: "dns: empty target"}
	}
	typ := strings.ToUpper(spec.GetDnsType())
	if typ == "" {
		typ = "A"
	}

	resolver := net.DefaultResolver
	var g *guard
	if server := strings.TrimSpace(spec.GetDnsServer()); server != "" {
		host, port, err := validate.DNSServer(server)
		if err != nil {
			return Result{Detail: "dns: invalid dns_server"}
		}
		// Check the server before the first query, so that a refusal gives
		// the fixed detail and nothing is sent.
		if _, err := r.pin(ctx, "dns", host); err != nil {
			return r.fail("dns", err)
		}
		g = &guard{allow: r.allow(), kind: "dns", res: r.resolver(), dial: (&net.Dialer{}).DialContext}
		target := net.JoinHostPort(host, port)
		resolver = &net.Resolver{
			PreferGo: true,
			// Every query goes to the checked server, whatever address the
			// resolver would have picked from the system configuration.
			Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return g.DialContext(ctx, network, target)
			},
		}
	}

	// The trailing dot makes the name fully qualified, so that the search
	// list of the system configuration is not applied.
	answers, err := lookupDNS(ctx, resolver, typ, name+".")
	if err != nil {
		if g != nil && g.blocked.Load() {
			return r.fail("dns", errBlocked)
		}
		return Result{Detail: "dns: " + dnsErrorText(err)}
	}
	if len(answers) == 0 {
		return Result{Detail: "dns: no records"}
	}
	if want := spec.GetExpect(); want != "" {
		for _, a := range answers {
			if strings.Contains(a, want) {
				return Result{OK: true}
			}
		}
		return Result{Detail: fmt.Sprintf("dns: %q not in answer %s", want, strings.Join(answers, ", "))}
	}
	return Result{OK: true}
}

// dnsErrorText describes a failed lookup without the resolver address that
// *net.DNSError names: with a dns_server that address comes from the system
// configuration and was never contacted.
func dnsErrorText(err error) string {
	var de *net.DNSError
	if !errors.As(err, &de) {
		return err.Error()
	}
	switch {
	case de.IsNotFound:
		return "no such host"
	case de.IsTimeout:
		return "timeout"
	}
	return de.Err
}

// lookupDNS returns the records of one type as text.
func lookupDNS(ctx context.Context, res *net.Resolver, typ, fqdn string) ([]string, error) {
	host := func(s string) string { return strings.TrimSuffix(s, ".") }
	var out []string
	switch typ {
	case "A", "AAAA":
		network := "ip4"
		if typ == "AAAA" {
			network = "ip6"
		}
		ips, err := res.LookupIP(ctx, network, fqdn)
		if err != nil {
			return nil, err
		}
		for _, ip := range ips {
			out = append(out, ip.String())
		}
	case "CNAME":
		c, err := res.LookupCNAME(ctx, fqdn)
		if err != nil {
			return nil, err
		}
		out = append(out, host(c))
	case "MX":
		mxs, err := res.LookupMX(ctx, fqdn)
		if err != nil {
			return nil, err
		}
		for _, mx := range mxs {
			out = append(out, fmt.Sprintf("%d %s", mx.Pref, host(mx.Host)))
		}
	case "TXT":
		txts, err := res.LookupTXT(ctx, fqdn)
		if err != nil {
			return nil, err
		}
		out = txts
	case "NS":
		nss, err := res.LookupNS(ctx, fqdn)
		if err != nil {
			return nil, err
		}
		for _, ns := range nss {
			out = append(out, host(ns.Host))
		}
	default:
		return nil, errors.New("unsupported dns_type " + typ)
	}
	return out, nil
}
