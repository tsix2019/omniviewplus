package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"sync"
	"syscall"
	"time"

	"github.com/tsix2019/omniviewplus/agent/collector"
	"github.com/tsix2019/omniviewplus/agent/config"
	"github.com/tsix2019/omniviewplus/agent/inventory"
	"github.com/tsix2019/omniviewplus/agent/metricsexport"
	"github.com/tsix2019/omniviewplus/agent/probe"
	"github.com/tsix2019/omniviewplus/agent/state"
	"github.com/tsix2019/omniviewplus/agent/transport"
	"github.com/tsix2019/omniviewplus/agent/upgrade"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	iprobe "github.com/tsix2019/omniviewplus/internal/probe"
	"github.com/tsix2019/omniviewplus/internal/selfupdate"
	"github.com/tsix2019/omniviewplus/proto/capability"
	"github.com/tsix2019/omniviewplus/proto/meta"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
	"github.com/tsix2019/omniviewplus/proto/validate"
	"google.golang.org/protobuf/proto"
)

const publicIPTimeout = 10 * time.Second

// saveState persists the device token; tests count the writes.
var saveState = state.Save

func runAgent(args []string) int {
	cfg, err := config.Load(args, os.Getenv)
	if errors.Is(err, flag.ErrHelp) {
		config.Usage(stdout)
		return 0
	}
	if err == nil {
		err = cfg.Validate()
	}
	// The configuration is checked here, inside the service callback, so
	// that the Windows service control manager receives the exit code (2,
	// or 11 after a rollback) as the service's own and applies the
	// recovery actions.
	start := func(ctx context.Context) int {
		if err != nil {
			fmt.Fprintln(stderr, "ovp-agent:", err)
			return startFailed(ctx, slog.New(slog.NewTextHandler(stderr, nil)))
		}
		return serve(ctx, cfg, clock.Real(), os.Exit)
	}
	// Started by the Windows service control manager: let it drive the lifetime.
	if handled, code := runAsService(start); handled {
		return code
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		// Restore default signal handling once a stop was requested, so a
		// second Ctrl-C ends the process even if shutdown hangs.
		<-ctx.Done()
		stop()
	}()
	return start(ctx)
}

// rollBackFailedStart is upgrade.RollBackFailedStart; tests replace it.
var rollBackFailedStart = upgrade.RollBackFailedStart

// startFailed returns the exit code of "run" when the agent cannot start: 2,
// or selfupdate.ExitRolledBack when an upgrade awaits confirmation and the
// previous binary is back in place (this version refuses something the
// previous one ran with, such as a hub address with user info since 0.5.0).
// Failures that a retry can cure return 2 directly instead.
func startFailed(ctx context.Context, log *slog.Logger) int {
	if rollBackFailedStart(ctx, upgradeHelperSpool(), log) {
		return selfupdate.ExitRolledBack
	}
	return 2
}

// serve wires the components together and runs until ctx is done. It
// returns the process exit code: 0 after a clean stop, 2 for a
// configuration problem (see startFailed).
func serve(ctx context.Context, cfg *config.Config, clk clock.Clock, exit func(int)) int {
	log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: cfg.Level()}))
	fail := func(err error) int {
		fmt.Fprintln(stderr, "ovp-agent:", err)
		return startFailed(ctx, log)
	}

	// Credentials: static token > token saved at enrollment > enrollment token.
	// A state file written for another hub is ignored (TokenFor returns "").
	token, err := cfg.StaticToken()
	if err != nil {
		return fail(err)
	}
	saved := &state.State{}
	if st, err := state.Load(cfg.StateDir); err != nil {
		log.Warn("ignoring unreadable state file", "dir", cfg.StateDir, "err", err)
	} else if st.TokenFor(cfg.Hub) != "" {
		saved = st
	}
	if token == "" {
		token = saved.Token
	}
	enroll, fingerprint := cfg.EnrollToken, ""
	if enroll != "" {
		fingerprint, err = state.Fingerprint(cfg.StateDir)
		if err != nil {
			log.Warn("cannot compute the machine fingerprint; enrollment is unavailable", "err", err)
			enroll = ""
		}
	}
	if token == "" && enroll == "" {
		return fail(errors.New("no credentials: set OVP_TOKEN, OVP_TOKEN_FILE or OVP_ENROLL_TOKEN"))
	}

	roots, err := caPool(cfg.CAFile)
	if err != nil {
		return fail(err)
	}
	hubClient := hubHTTPClient(roots)
	allow, err := iprobe.ParseAllowlist(cfg.ProbeAllow)
	if err != nil {
		return fail(err)
	}
	// bg is the work serve waits for before it returns, the router
	// collector's WAN probe loop among it.
	var bg tasks
	// Like setupDeep below, before the first call to any collector.
	if err := setupRouter(ctx, cfg, clk, log, true, bg.goFunc); err != nil {
		return fail(err)
	}
	sw := newAgentStatus(cfg, clk, log) // nil without OVP_STATUS_FILE
	if unknown := collector.Unknown(cfg.Collectors); len(unknown) > 0 {
		log.Warn("unknown collectors in configuration", "names", unknown)
	}
	// setupDeep and setupClients must run before the first call to any
	// collector (runner.Unsupported, the extension's capabilities and the
	// Hello below); setupDeep hands them the shutdown context.
	ds := deepSettingsFrom(cfg, false)
	setupDeep(ctx, ds, clk)
	setupClients(cfg)
	enabled := collector.Enabled(cfg.Collectors)
	// The runner is not safe for concurrent use: only the transport loop
	// calls it, through Options.Collect.
	runner := collector.NewRunner(enabled, clk, log)
	// HTTPS probes trust the hub's private CA (OVP_CA_FILE) too; roots is
	// nil without one, which means the system roots. Multistep probes send
	// write requests only with the local probe_write opt-in.
	if cfg.ProbeWrite {
		log.Warn("probe_write is on: multistep probes may send POST, PUT and DELETE requests with bodies to allowed targets")
	}
	// The probe kinds this host can run are declared in each Hello: icmp
	// only without extra privileges (D9, decided at start-up), container
	// only while the Docker socket can be reached (--enable-docker, D1).
	probeRunner := probe.NewRunner(allow, clk, cfg.DockerHost, roots)
	probeRunner.AllowWrite = cfg.ProbeWrite
	probeRunner.Log = log
	if probeRunner.Pinger == nil {
		log.Info("icmp probes are not available: this process may not open an ICMP socket (see net.ipv4.ping_group_range)")
	}
	sched := probe.NewScheduler(probeRunner, clk, log)
	// The extension sends snapshots and log chunks through client.Send, which
	// never blocks and reports false while offline or after Run returned.
	// client is set before anything can call the send function: the
	// extension only sends from ext.Run and the transport loop, both started
	// after transport.New.
	var client *transport.Client
	ext := newExtension(ctx, ds, enabled, func(m *ovpv1.AgentMessage) bool {
		return client != nil && client.Send(m)
	}, clk, log)
	// What this host can do is asked again for every connection's Hello: a
	// container runtime that starts after the agent brings its snapshot, log
	// and probe capabilities with the next reconnect.
	capabilities := func() []string {
		caps := append(ext.Capabilities(), probeRunner.Capabilities()...)
		if ghrelease.HasKey() {
			// A release build refuses pushed upgrades without a valid signature;
			// the hub must know before it pushes one (plan p2-07, D33).
			caps = append(caps, capability.UpgradeSigned)
		}
		return caps
	}
	hello, err := buildHello(ctx, cfg, runner.Unsupported(), capabilities())
	if err != nil {
		return fail(err)
	}
	up, err := upgrade.New(upgrade.Options{
		HubURL:         cfg.Hub,
		HTTPClient:     hubClient,
		InstallType:    hello.InstallType,
		UpdateCheck:    cfg.UpdateCheck,
		CurrentVersion: meta.Version,
		Clock:          clk,
		Log:            log,
		Exit:           exit,
		Helper:         upgradeHelperSpool(),
	})
	if err != nil {
		return fail(err)
	}

	// Optional local Prometheus endpoint (phase-2 spec 8.5); off unless metrics_listen is set.
	var (
		metricsExp *metricsexport.Exporter
		metricsLn  net.Listener
	)
	if cfg.MetricsListen != "" {
		metricsLn, err = net.Listen("tcp", cfg.MetricsListen)
		if err != nil {
			// Most likely the port is still taken: the service manager
			// retries. Guard has not started yet; a pending upgrade is
			// decided once a later start gets past this bind.
			fmt.Fprintln(stderr, "ovp-agent: metrics_listen:", err)
			return 2
		}
		if metricsexport.Exposed(cfg.MetricsListen) {
			log.Warn("the local /metrics endpoint has no authentication and is reachable from other hosts",
				"addr", cfg.MetricsListen)
		}
		metricsExp = newMetricsExporter(cfg.MetricsListen, os.Hostname, log)
		log.Info("serving local /metrics", "addr", metricsLn.Addr().String())
	}

	var (
		samples     sampleBuf
		welcomed    = make(chan struct{})
		welcomeOnce sync.Once
		ipClient    = &http.Client{Timeout: publicIPTimeout}
	)
	client, err = transport.New(transport.Options{
		HubURL:      cfg.Hub,
		Token:       token,
		EnrollToken: enroll,
		Fingerprint: fingerprint,
		Hello:       hello,
		// Runs on the transport loop, like Collect: the runner is only ever
		// used from there.
		BuildHello: helloBuilder(hello, runner.Unsupported, capabilities, log),
		HTTPClient: hubClient,
		Clock:      clk,
		Log:        log,
		Collect: func(ctx context.Context) []*ovpv1.Sample {
			collected := runner.Collect(ctx)
			if metricsExp != nil {
				metricsExp.Update(collected, clk.Now())
			}
			return samples.convert(collected)
		},
		DrainProbes: sched.Drain, // runs cut short by shutdown are never recorded
		SetProbes:   sched.SetSpecs,
		Hardware:    inventory.Hardware,
		NetInfo: func(ctx context.Context) ([]byte, error) {
			return inventory.NetInfo(ctx, cfg.PublicIPURL, ipClient)
		},
		OnWelcome: func(w *ovpv1.Welcome) {
			// The hub issues a device token whenever we authenticate with the
			// enrollment token (first enrollment or a rotation). The state
			// file is written only when that token differs from the stored one.
			// Called on the transport loop only, so saved needs no lock.
			if t := w.GetIssuedToken(); t != "" && (t != saved.Token || w.GetDeviceId() != saved.DeviceID) {
				st := &state.State{DeviceID: w.GetDeviceId(), Token: t, Hub: cfg.Hub}
				if err := saveState(cfg.StateDir, st); err != nil {
					log.Error("cannot save the device token; the agent will enroll again after a restart", "err", err)
				} else {
					saved = st
				}
			}
			sw.Connected(w.GetDeviceId())
			welcomeOnce.Do(func() { close(welcomed) })
		},
		OnUpgrade: func(u *ovpv1.Upgrade) {
			// The transport calls this on its own goroutine; serve waits for
			// it so a stop never interrupts a binary replacement.
			bg.do(func() {
				if res := up.Handle(ctx, u); res != nil {
					client.SendUpgradeResult(res)
				}
			})
		},
		OnConnected:    ext.OnConnected,
		OnDisconnected: ext.OnDisconnected,
		HandleHub:      ext.HandleHub,
		// The status file records every failed connection attempt, also
		// the final protocol mismatch, and when the last report went out.
		OnConnError:  sw.Disconnected,
		OnReportSent: sw.Reported,
	})
	if err != nil {
		if metricsLn != nil {
			metricsLn.Close()
		}
		return fail(err)
	}

	if metricsLn != nil {
		bg.goFunc(func() {
			if err := metricsexport.Serve(ctx, metricsLn, metricsExp); err != nil {
				log.Error("local /metrics endpoint stopped", "err", err)
			}
		})
	}
	bg.goFunc(func() { sched.Run(ctx) })
	bg.goFunc(func() { ext.Run(ctx) })
	bg.goFunc(func() {
		// After a self-upgrade: confirm the new binary once the hub accepts
		// it, or roll back and exit after 60 seconds.
		if up.Guard(ctx, welcomed) {
			client.SendUpgradeResult(&ovpv1.UpgradeResult{Version: meta.Version, Ok: true})
		}
	})

	stopStatus := sw.Start(ctx)
	defer stopStatus() // removes the status file after a clean stop
	log.Info("starting", "version", meta.Version, "hub", config.HubForLog(cfg.Hub))
	if err := client.Run(ctx); errors.Is(err, transport.ErrProtocolMismatch) {
		// Reconnecting cannot help. Stay up so the service manager does not
		// restart us in a loop; a pending upgrade still rolls back via Guard.
		log.Error("the hub does not support this agent's protocol version; upgrade the hub or this agent")
		<-ctx.Done()
	}
	bg.wait()
	log.Info("stopped")
	return 0
}

// newMetricsExporter returns the exporter for the local /metrics endpoint
// bound to listen. Requests must name the endpoint in Host, so that web pages
// cannot read it through DNS rebinding: an IP, localhost, the host of listen,
// and, when the bind reaches beyond loopback and Prometheus scrapes by name,
// this machine's hostname.
func newMetricsExporter(listen string, hostname func() (string, error), log *slog.Logger) *metricsexport.Exporter {
	e := metricsexport.New()
	e.Log = log
	if host, _, err := net.SplitHostPort(listen); err == nil {
		e.AllowHost(host)
	}
	if metricsexport.Exposed(listen) {
		if name, err := hostname(); err == nil {
			e.AllowMachineHostname(name)
		}
	}
	return e
}

// buildHello describes this agent to the hub.
func buildHello(ctx context.Context, cfg *config.Config, unsupported, capabilities []string) (*ovpv1.Hello, error) {
	hostname, _ := os.Hostname()
	platform, kernel := inventory.Platform(ctx)
	typ, _ := installType()
	h := &ovpv1.Hello{
		Protocol:           ovpv1.ProtocolVersion,
		AgentVersion:       meta.Version,
		InstallType:        typ,
		Hostname:           hostname,
		Os:                 runtime.GOOS,
		Arch:               runtime.GOARCH,
		Platform:           platform,
		Kernel:             kernel,
		UnsupportedMetrics: unsupported,
		Capabilities:       capabilities,
		NameHint:           cfg.Name,
	}
	if err := validate.Hello(h); err != nil {
		return nil, fmt.Errorf("cannot describe this host to the hub: %w", err)
	}
	return h, nil
}

// helloBuilder returns the transport's BuildHello: base with the
// unsupported metrics and capabilities asked for again, validated as the
// first Hello was. It returns nil, so that the transport sends the previous
// Hello, if the result does not validate.
func helloBuilder(base *ovpv1.Hello, unsupported, capabilities func() []string, log *slog.Logger) func() *ovpv1.Hello {
	if log == nil {
		log = slog.Default()
	}
	return func() *ovpv1.Hello {
		h := proto.Clone(base).(*ovpv1.Hello)
		// Copies: validate.Hello filters the lists in place.
		h.UnsupportedMetrics = append([]string(nil), unsupported()...)
		h.Capabilities = append([]string(nil), capabilities()...)
		if err := validate.Hello(h); err != nil {
			log.Warn("cannot describe this host to the hub again; sending the previous Hello", "err", err)
			return nil
		}
		return h
	}
}

// caPool returns the system roots plus the certificates in caFile
// (OVP_CA_FILE), or nil for the system roots alone when caFile is empty.
func caPool(caFile string) (*x509.CertPool, error) {
	if caFile == "" {
		return nil, nil
	}
	pem, err := os.ReadFile(caFile)
	if err != nil {
		return nil, fmt.Errorf("ca_file: %w", err)
	}
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	if !pool.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("ca_file %s contains no PEM certificate", caFile)
	}
	return pool, nil
}

// hubHTTPClient returns the client used for the WebSocket handshake and for
// downloads from the hub. roots, when not nil, replaces the system roots.
func hubHTTPClient(roots *x509.CertPool) *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if roots != nil {
		tr.TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
	}
	return &http.Client{Transport: tr}
}

// sampleBuf converts collector samples to protocol samples, reusing the
// message structs between reports to keep the heap small. This is safe
// because the transport encodes a report before it collects the next one.
type sampleBuf struct{ pool []*ovpv1.Sample }

func (b *sampleBuf) convert(in []collector.Sample) []*ovpv1.Sample {
	for len(b.pool) < len(in) {
		b.pool = append(b.pool, &ovpv1.Sample{})
	}
	out := b.pool[:len(in)]
	for i, s := range in {
		out[i].Metric, out[i].Label, out[i].Value = s.Metric, s.Label, s.Value
	}
	return out
}

// tasks tracks the work serve waits for before it returns. Once wait has
// begun, new work is refused.
type tasks struct {
	mu      sync.Mutex
	stopped bool
	wg      sync.WaitGroup
}

func (t *tasks) enter() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.stopped {
		return false
	}
	t.wg.Add(1)
	return true
}

// do runs f on the calling goroutine, unless serve is already stopping.
func (t *tasks) do(f func()) {
	if !t.enter() {
		return
	}
	defer t.wg.Done()
	f()
}

// goFunc runs f on a new goroutine, unless serve is already stopping.
func (t *tasks) goFunc(f func()) {
	if !t.enter() {
		return
	}
	go func() {
		defer t.wg.Done()
		f()
	}()
}

func (t *tasks) wait() {
	t.mu.Lock()
	t.stopped = true
	t.mu.Unlock()
	t.wg.Wait()
}
