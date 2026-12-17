package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/hub/alert"
	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/attention"
	"github.com/tsix2019/omniviewplus/hub/backups3"
	"github.com/tsix2019/omniviewplus/hub/clients"
	"github.com/tsix2019/omniviewplus/hub/config"
	"github.com/tsix2019/omniviewplus/hub/dashboard"
	"github.com/tsix2019/omniviewplus/hub/deep"
	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/installer"
	"github.com/tsix2019/omniviewplus/hub/maintenance"
	"github.com/tsix2019/omniviewplus/hub/mobile"
	"github.com/tsix2019/omniviewplus/hub/notify"
	"github.com/tsix2019/omniviewplus/hub/prober"
	"github.com/tsix2019/omniviewplus/hub/promexport"
	reportsvc "github.com/tsix2019/omniviewplus/hub/report" // "report" is the doctor's type in admin.go
	"github.com/tsix2019/omniviewplus/hub/secret"
	"github.com/tsix2019/omniviewplus/hub/sso"
	"github.com/tsix2019/omniviewplus/hub/statuspage"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/hub/stream"
	"github.com/tsix2019/omniviewplus/hub/traffic"
	"github.com/tsix2019/omniviewplus/hub/update"
	"github.com/tsix2019/omniviewplus/hub/webui"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/selfupdate"
	"github.com/tsix2019/omniviewplus/proto/meta"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

// shutdownGrace bounds how long in-flight HTTP requests may take to finish
// when the hub stops. It is an I/O deadline and uses real time.
const shutdownGrace = 5 * time.Second

// A graceful stop (decision P6-z) must end well inside Docker's default 10 s
// before SIGKILL, or the deferred st.Close never runs. stopBudget bounds it
// from the moment the stop begins: in-flight requests get up to
// shutdownGrace of it, and the open alert digests are sent (one attempt
// each, notify.Dispatcher.Shutdown) in the time left, at most
// digestFlushGrace and at least minDigestFlush. These are I/O deadlines and
// use real time.
const (
	stopBudget       = 8 * time.Second
	digestFlushGrace = 5 * time.Second
	minDigestFlush   = 1 * time.Second
)

// digestFlushTime is how long the digest flush may take when it starts at
// now, for a stop that began at began (zero when unknown).
func digestFlushTime(began, now time.Time) time.Duration {
	if began.IsZero() {
		return digestFlushGrace
	}
	return max(minDigestFlush, min(digestFlushGrace, began.Add(stopBudget).Sub(now)))
}

// idleTimeout closes keep-alive connections that sit idle this long.
const idleTimeout = 120 * time.Second

// testOnListen, when set by a test, receives the listening address.
var testOnListen func(net.Addr)

// testOnAPI, when set by a test, receives the API server once every route
// is registered, before the hub listens.
var testOnAPI func(*api.Server)

// testOnBundledImport, when set by a test, is called when the import of the
// bundled agents has finished (or was skipped).
var testOnBundledImport func()

// testOnReportsStart, when set by a test, is called right before the report
// scheduler starts, with the store, so that the test can see what the
// maintenance runner had done by then.
var testOnReportsStart func(st *store.Store)

// app is everything `ovp-hub serve` wires together. Later plans extend it at
// the comments marked "app:fields" and "wire:...".
type app struct {
	cfg          *config.Config
	clk          clock.Clock
	log          *slog.Logger
	box          *secret.Box
	st           *store.Store
	ing          *ingest.Hub
	mux          *http.ServeMux
	bus          *stream.Bus
	api          *api.Server
	statusPublic *statuspage.Public // phase-2 plan 4: wraps the root handler
	// app:fields - later plans add their components here
	// (plan 4: bus *stream.Bus, api *api.Server; plan 5: alerts *alert.Engine).

	// Receivers of the ingest callbacks. Append to these only before
	// listenAndServe starts; they are read without locking afterwards.
	// Every sink is called synchronously on the agent connection's read
	// loop (statusSinks additionally under ingest's hub-wide status lock,
	// so a slow status sink stalls every device's online/offline change).
	// A sink must return quickly, well under ovpv1.PingTimeout, handing
	// slow work to another goroutine, and must not call back into a.ing.
	reportSinks []func(deviceID int64, tsMS int64, samples []*ovpv1.Sample)
	probeSinks  []func(deviceID int64, r *ovpv1.ProbeResult)
	statusSinks []func(deviceID int64, online bool)
	// snapshotSinks (v0.2) receive every stored state snapshot.
	snapshotSinks []func(deviceID int64, kind string, updatedAtMS int64)

	tasks []func(ctx context.Context)

	// onShutdown runs when the HTTP server's graceful shutdown begins, before
	// it waits for in-flight requests: end long-lived responses here. Later
	// plans may append to it; append only before listenAndServe starts.
	onShutdown []func()

	// onListen, if set, runs once the listener is bound and the HTTP server
	// has been started. afterSettle is started only if it returns true.
	onListen func() bool

	// beforeOpen, if set, runs right before the database is opened (and
	// migrated); an error fails the start.
	beforeOpen func(ctx context.Context) error

	// afterSettle, if set, is started as a background task once onListen has
	// confirmed a pending self-update (or none was pending). Its context is
	// cancelled on shutdown and shutdown waits for it, like a.tasks.
	afterSettle func(ctx context.Context)

	// stopBegan is when listenAndServe began to shut down (real time); the
	// digest flush uses the rest of stopBudget. Zero until then.
	stopBegan time.Time
}

// background registers a goroutine that runs while the hub serves. Its
// context is cancelled on shutdown and serve waits for it to return.
func (a *app) background(fn func(ctx context.Context)) { a.tasks = append(a.tasks, fn) }

func (a *app) onReport(deviceID int64, tsMS int64, samples []*ovpv1.Sample) {
	for _, fn := range a.reportSinks {
		fn(deviceID, tsMS, samples)
	}
}

func (a *app) onProbe(deviceID int64, r *ovpv1.ProbeResult) {
	for _, fn := range a.probeSinks {
		fn(deviceID, r)
	}
}

func (a *app) onStatus(deviceID int64, online bool) {
	for _, fn := range a.statusSinks {
		fn(deviceID, online)
	}
}

func (a *app) onSnapshot(deviceID int64, kind string, updatedAtMS int64) {
	for _, fn := range a.snapshotSinks {
		fn(deviceID, kind, updatedAtMS)
	}
}

func cmdServe(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	cfg, rest, code, ok := loadConfig(args, stdout, stderr)
	if !ok {
		return code
	}
	if len(rest) > 0 {
		fmt.Fprintf(stderr, "ovp-hub serve: unexpected argument %q\n", rest[0])
		return 2
	}
	log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: cfg.SlogLevel()}))
	slog.SetDefault(log)
	a := &app{cfg: cfg, clk: clock.Real(), log: log, mux: http.NewServeMux()}
	// A pending self-update is settled at most once: confirmed when the
	// listener is up, or rolled back when the hub fails before that. The
	// database snapshot taken before migrating goes with it (preupdate.go):
	// discarded on confirmation, restored on rollback.
	snap := newPreUpdate(cfg.DBPath(), meta.Version, log)
	su := hubSelfUpdate
	su.RestoreData, su.DiscardData = snap.restore, snap.discard
	a.beforeOpen = func(ctx context.Context) error { return snap.prepare(ctx, su.Pending()) }
	settled := false
	a.onListen = func() bool {
		settled = true
		return update.Settle(su, nil, log) == 0
	}
	if err := a.serve(ctx); err != nil {
		log.Error("ovp-hub: stopped with an error", "err", err)
		switch {
		case settled:
		case ctx.Err() != nil:
			// Told to stop while starting: that is no verdict on this binary.
			if hubSelfUpdate.Pending() {
				log.Warn("ovp-hub: stopped before listening; the pending self-update is left for the next start to settle")
			}
		default:
			// serve has returned, so everything it opened is closed again.
			if code := update.Settle(su, err, log); code != 0 {
				return code
			}
		}
		return 1
	}
	return 0
}

// bundledAgentsDir returns the agents/ directory that releases and Docker
// images ship next to ovp-hub. selfupdate.Executable resolves symbolic links,
// so this is the directory "ovp-hub update" fills. Tests replace it.
var bundledAgentsDir = func() (string, error) {
	exe, err := selfupdate.Executable()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(exe), "agents"), nil
}

// hubSelfUpdate is the self-update state cmdServe settles; tests replace it.
var hubSelfUpdate = update.SelfUpdate{Pending: selfupdate.Pending, Confirm: selfupdate.Confirm, Rollback: selfupdate.Rollback}

// serve builds the components in dependency order and blocks until ctx ends
// or the HTTP server fails.
func (a *app) serve(ctx context.Context) (err error) {
	cfg := a.cfg
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return fmt.Errorf("data directory: %w", err)
	}
	box, err := secret.Open(cfg.DataDir, cfg.MasterKey)
	if err != nil {
		return err
	}
	a.box = box

	if a.beforeOpen != nil {
		if err := a.beforeOpen(ctx); err != nil {
			return err
		}
	}
	st, err := store.Open(ctx, cfg.DBPath(), a.clk)
	if err != nil {
		return err
	}
	a.st = st
	// Close commits the buffered samples; losing them is an error.
	defer func() {
		if cerr := st.Close(); cerr != nil {
			a.log.Error("ovp-hub: closing the database failed; buffered samples may be lost", "err", cerr)
			err = errors.Join(err, fmt.Errorf("closing the database: %w", cerr))
		}
	}()

	// wire:bus - plan 4 creates the event bus here (stream.NewBus) and
	// appends its publishers to a.reportSinks, a.probeSinks, a.statusSinks.
	a.bus = stream.NewBus()
	bridge := stream.NewBridge(a.bus, a.clk)
	a.reportSinks = append(a.reportSinks, bridge.OnReport)
	a.probeSinks = append(a.probeSinks, bridge.OnProbe)
	a.statusSinks = append(a.statusSinks, bridge.OnStatus)
	// deep (phase-2 plan 1): publish snapshot updates on the event bus.
	a.snapshotSinks = append(a.snapshotSinks, deep.SnapshotPublisher(a.bus))

	a.ing = ingest.New(ingest.Options{
		Store:          st,
		Clock:          a.clk,
		ReportInterval: cfg.ReportInterval,
		HubVersion:     meta.Version,
		OnReport:       a.onReport,
		OnProbe:        a.onProbe,
		OnStatus:       a.onStatus,
		OnSnapshot:     a.onSnapshot,
	})
	a.mux.HandleFunc("GET /healthz", healthz)
	a.mux.Handle("GET /ws/agent", a.ing)

	// wire:api - plan 4 creates the REST server here (api.New) and mounts
	// a.api.Handler() once on "/": it serves /api/v1/ and, through its
	// fallback, the web panel. Later plans register routes with a.api.Handle.
	//
	// Shutdown order: ing.Close runs before the background tasks stop, so
	// agent handlers may still call the bridge's sinks while bridge.Run is
	// alive. The sinks only publish to the bus, which never blocks and needs
	// no closing; a late Tick's Boost after ing.Close finds no agent.
	bridge.SetBooster(a.ing.Boost)
	a.background(bridge.Run)
	a.api = api.New(api.Deps{Store: st, Ingest: a.ing, Bus: a.bus, Secret: box, Clock: a.clk, Config: cfg})
	// Until the first administrator exists, creating one needs a one-time
	// code that only someone with access to this host can read.
	code, err := a.api.PrepareSetup(ctx)
	if err != nil {
		return err
	}
	if code != "" {
		a.log.Warn("ovp-hub: no administrator yet. Open the panel and enter this one-time setup code in the setup wizard. "+
			"It is also in the file below, and a new one is generated at every start until setup is done.",
			"setup_code", code, "file", filepath.Join(cfg.DataDir, api.SetupCodeFile))
	}
	if msg := proxyStartupWarning(cfg); msg != "" {
		a.log.Warn("ovp-hub: " + msg)
	}
	if msg := retentionStartupWarning(cfg); msg != "" {
		a.log.Warn("ovp-hub: " + msg)
	}
	// Precompute the unknown-user login hash without delaying startup; the
	// task returns as soon as it is done.
	a.background(func(context.Context) { a.api.WarmAuth() })
	a.api.SetFallback(webui.Handler())
	// One mount serves /api/v1/, a JSON 404 for other /api/ paths and the
	// web panel; "GET /healthz" and "GET /ws/agent" above are more specific
	// patterns and keep winning.
	a.mux.Handle("/", a.api.Handler())
	// Open event streams would hold srv.Shutdown for the whole grace period.
	a.onShutdown = append(a.onShutdown, a.api.CloseStreams)
	// deep (phase-2 plan 1): snapshot and container-log routes. Open log
	// streams are ended when shutdown begins, like the event streams.
	deepSvc := deep.New(a.st, a.ing, a.clk)
	deepSvc.RegisterRoutes(a.api)
	a.onShutdown = append(a.onShutdown, deepSvc.Shutdown)
	// clients (phase-5 plan 3): per-client router traffic, operators and
	// above; the only package that reads client data from the store.
	clients.New(clients.Options{Store: a.st, Secret: a.box, Clock: a.clk, Retention: cfg.Retention.Clients}).RegisterRoutes(a.api)

	// wire:alert - plan 5 creates notify.NewDispatcher and alert.NewEngine
	// here, calls RegisterRoutes and a.background(engine.Run).
	disp := notify.NewDispatcher(a.st, a.box, a.clk)
	// A graceful stop sends the open alert digests before closing (phase 6
	// spec, section 3.2). This runs after the background tasks have stopped
	// and before the store closes (the store's defer is registered earlier).
	defer func() {
		fctx, cancel := context.WithTimeout(context.Background(), digestFlushTime(a.stopBegan, time.Now()))
		defer cancel()
		disp.Shutdown(fctx)
	}()
	disp.SetPublicURL(a.cfg.PublicURL)
	// Phase 4: the app channel pushes to paired phones through the relay.
	// It holds the store, so it belongs to this dispatcher (Use), not to the
	// global channel registry: serve can run more than once in a process
	// (p4-01 preflight C1). meta.PushRelayURL is the built-in relay, set at
	// build time from OVP_PUSH_RELAY_URL and empty unless set.
	disp.Use(notify.NewAppChannel(a.st, meta.PushRelayURL))
	a.api.OnSecurity(disp.Security)

	engine := alert.NewEngine(a.st, a.ing, disp, a.bus, a.clk, a.cfg.PublicURL)
	engine.SetReportInterval(a.cfg.ReportInterval)
	engine.RegisterRoutes(a.api)
	a.background(engine.Run)

	// Periodic reports (phase 5 plan 2): sent through the same dispatcher
	// as alerts. The scheduler is started below, once the maintenance
	// runner has rolled up.
	reports := reportsvc.NewService(a.st, disp, a.clk, a.cfg.PublicURL)
	reports.RegisterRoutes(a.api)

	// Phase 4: the phone app's routes (pairing, sign-in, push registration,
	// the list of paired phones). The app channel is on disp above.
	// push_available is per user: disp knows the app channels and opens
	// their configs.
	mobile.New(mobile.Options{Store: a.st, Ingest: a.ing, Clock: a.clk, PublicURL: a.cfg.PublicURL,
		PushAvailable: disp.PushAvailable}).RegisterRoutes(a.api)

	// Probes the hub runs itself (runner=hub), and the heartbeat endpoint
	// of push probes. A bad OVP_HUB_PROBE_ALLOW was already refused by
	// config.Load; NewRunner fails only on a spec it cannot parse.
	probeRunner, err := prober.NewRunner(a.cfg.HubProbeAllow, a.cfg.ProbeWrite, a.clk, a.log)
	if err != nil {
		return fmt.Errorf("OVP_HUB_PROBE_ALLOW: %w", err)
	}
	hubProber := prober.New(prober.Options{Store: a.st, Clock: a.clk, Runner: probeRunner, Log: a.log})
	hubProber.RegisterRoutes(a.api)
	a.background(hubProber.Run)

	// Traffic ledger (phase-2 plan 3): counts every report, writes derived
	// traffic.* metrics periodically. The report sink only queues counter
	// values; the recorder task writes them, so a busy store writer never
	// holds an agent's read loop.
	ledger, err := traffic.NewLedger(ctx, a.st, a.clk)
	if err != nil {
		return fmt.Errorf("traffic ledger: %w", err)
	}
	a.reportSinks = append(a.reportSinks, ledger.Observe)
	a.background(ledger.RunRecorder)
	a.background(func(ctx context.Context) {
		ledger.Run(ctx, traffic.DeriveInterval(a.cfg.ReportInterval))
	})
	ledger.RegisterRoutes(a.api)

	// v0.4 display features (phase-2 plan 4): needs-attention list,
	// dashboards, status pages. A device counts as online while its agent is
	// connected, not only by last_seen.
	att := attention.New(a.st, a.clk, meta.Version, a.ing.Online)
	att.RegisterRoutes(a.api)
	// Phase 5: the read-only MCP endpoint on the root mux and its admin
	// setting; off until an admin enables it. It shares att's cache.
	a.wireMCP(att)
	dashboard.RegisterRoutes(a.api, a.st, a.clk)
	a.statusPublic = statuspage.NewPublic(statuspage.PublicOptions{
		Store:  a.st,
		Clock:  a.clk,
		WebFS:  webui.FS(),
		Online: a.ing.Online,
		// ClientIP stays nil, which means api.ClientIP: realIP (the root
		// middleware, outside Wrap) has already put the real client address
		// into r.RemoteAddr, honouring OVP_TRUSTED_PROXIES.
	})
	a.statusPublic.RegisterRoutes(a.api) // public JSON and badges, via HandlePublic
	// Management routes (operator). public_url's host may not be bound as a
	// custom domain: agents, installers and push probes use it.
	statuspage.RegisterRoutes(a.api, a.st, a.clk, a.statusPublic, cfg.PublicURL)
	// Load the custom domains now, so they are isolated from the first
	// request on. A failure is not fatal: the first request retries.
	if err := a.statusPublic.PrimeDomains(ctx); err != nil {
		a.log.Error("statuspage: could not load the custom domains; retrying on the first request", "err", err)
	}

	// sso (phase-2 plan 5): OIDC sign-in. The redirect URI is derived from
	// public_url; login sessions are created by a.api.StartSession.
	ssoSvc := sso.New(sso.Options{
		Store:     a.st,
		Secret:    a.box,
		Clock:     a.clk,
		PublicURL: a.cfg.PublicURL,
	})
	ssoSvc.RegisterRoutes(a.api)

	// promexport (phase-2 plan 5): GET /metrics.
	promexport.New(promexport.Options{Store: a.st, Clock: a.clk, Online: a.ing.Online}).RegisterRoutes(a.api)

	// backups3 (phase-2 plan 5): upload each successful local backup to S3.
	s3cfg := backups3.Config{
		Endpoint:  a.cfg.Backup.S3.Endpoint,
		Region:    a.cfg.Backup.S3.Region,
		Bucket:    a.cfg.Backup.S3.Bucket,
		Prefix:    a.cfg.Backup.S3.Prefix,
		AccessKey: a.cfg.Backup.S3.AccessKey,
		SecretKey: a.cfg.Backup.S3.SecretKey,
		Keep:      a.cfg.Backup.S3.Keep,
		AllowHTTP: a.cfg.S3AllowHTTP,
	}
	if s3cfg.PartlySet() {
		a.log.Warn("S3 backup is off: backup.s3.endpoint and backup.s3.bucket are empty, but other backup.s3 settings are set")
	}
	if s3cfg.Enabled() {
		// A nil transport keeps backups3's dial guard against cloud
		// metadata addresses.
		s3client, err := backups3.New(s3cfg, nil)
		if err != nil {
			return err // a half-filled backup.s3 section stops start-up with a clear message
		}
		if s3cfg.PlainHTTPRemote() { // accepted only with s3_allow_http
			a.log.Warn("s3_allow_http: the S3 backup endpoint uses plain http to a host that is not loopback; the backups (the whole database) travel unencrypted",
				"endpoint", config.RedactEndpoint(s3cfg.Endpoint))
		}
		// One background worker uploads at a time; it stops with the
		// other background tasks, before the store is closed. Each run is
		// bounded by 2 h. The hook only queues, so it never blocks or
		// fails the local backup.
		uploader := backups3.NewUploader(s3client, a.st, a.clk, a.log)
		a.background(uploader.Run)
		maintenance.SetOffsite(func(_ context.Context, info maintenance.BackupInfo, path string) {
			uploader.Enqueue(path, info.Name)
		})
		defer maintenance.SetOffsite(nil)
		a.log.Info("s3 backup enabled", "s3", a.cfg.Backup.S3)
	}
	backups3.RegisterRoutes(a.api, s3cfg, a.st)

	// wire:update - plan 7 adds the update checker, the /dl/ and installer
	// routes and a.ing.OnUpgradeResult here.
	//
	// The installer's /dl/ route needs the repository, so a repository that
	// cannot be opened fails the start.
	agentRepo, err := update.OpenRepo(filepath.Join(cfg.DataDir, "agents"))
	if err != nil {
		return fmt.Errorf("open agent repository: %w", err)
	}
	// The bundled agents are imported only once a pending self-update is
	// confirmed: an updated hub that fails to start must not leave its newer
	// agents in the repository for the rolled-back hub to serve. Until the
	// import is done, /dl/ just does not list them. Agents newer than this
	// hub are skipped too, as they remain next to a rolled-back binary.
	a.afterSettle = func(ctx context.Context) {
		if testOnBundledImport != nil {
			defer testOnBundledImport()
		}
		dir, err := bundledAgentsDir()
		if err != nil {
			a.log.Warn("could not locate the executable; bundled agent binaries are not imported", "error", err)
			return
		}
		n, err := agentRepo.ImportUpTo(ctx, dir, meta.Version)
		switch {
		case ctx.Err() != nil:
			a.log.Info("import of bundled agent binaries interrupted by shutdown", "count", n)
		case err != nil:
			a.log.Warn("could not import bundled agent binaries", "error", err)
		case n > 0:
			a.log.Info("imported bundled agent binaries", "count", n)
		}
	}
	// update.New registers the hub's only OnUpgradeResult handler.
	updater := update.New(update.Options{
		Settings:  a.st,
		Devices:   a.st,
		Agents:    a.ing,
		Clock:     a.clk,
		GitHub:    &ghrelease.Client{Repo: meta.Repo, Mirror: cfg.Update.GitHubMirror, HTTP: &http.Client{Timeout: 15 * time.Minute}},
		Repo:      agentRepo,
		Enabled:   cfg.Update.Check,
		Version:   meta.Version,
		PublicURL: cfg.PublicURL,
		Logger:    a.log,
	})
	updater.RegisterRoutes(a.api)
	a.background(updater.Run)
	// Public routes, mounted on the root mux (behind realIP), never through
	// a.api.Handle; their patterns are more specific than "/".
	installer.New(installer.Options{Repo: agentRepo, PublicURL: cfg.PublicURL, Version: meta.Version}).Register(a.mux)

	m := maintenance.New(maintenance.Options{
		Store:            st,
		Clock:            a.clk,
		Logger:           a.log,
		DataDir:          cfg.DataDir,
		MinFreeMB:        cfg.MinFreeMB,
		RetentionRaw:     cfg.Retention.Raw,
		RetentionM1:      cfg.Retention.M1,
		RetentionH1:      cfg.Retention.H1,
		RetentionAlerts:  cfg.Retention.Alerts,
		RetentionAudit:   cfg.Retention.Audit,
		RetentionClients: cfg.Retention.Clients,
		BackupDir:        cfg.Backup.Dir,
		BackupInterval:   cfg.Backup.Interval,
		BackupKeep:       cfg.Backup.Keep,
	})
	a.background(m.Run)
	// The report scheduler checks every minute. It starts after the
	// maintenance runner's first rollup pass: a report waits until the
	// hourly rollup has passed its period (decision P5-h), and before that
	// pass the watermark is the one left from before a downtime, which
	// would postpone a catch-up send by a minute, past its window if the
	// hub came back in the window's last minute.
	a.background(func(ctx context.Context) {
		select {
		case <-m.FirstRollup():
			if testOnReportsStart != nil {
				testOnReportsStart(a.st)
			}
			reports.Run(ctx)
		case <-ctx.Done():
		}
	})

	if testOnAPI != nil {
		testOnAPI(a.api)
	}
	return a.listenAndServe(ctx)
}

func healthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, `{"status":"ok"}`+"\n")
}

// realIP rewrites r.RemoteAddr to the real client address when the request
// came through a trusted proxy, so that handlers can simply read RemoteAddr.
func realIP(next http.Handler, trusted []netip.Prefix) http.Handler {
	if len(trusted) == 0 {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, port, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			port = "0"
		}
		r = api.NoteForwardedProto(r, trusted) // must see the direct peer: before the rewrite
		r.RemoteAddr = net.JoinHostPort(config.ClientIP(r, trusted), port)
		next.ServeHTTP(w, r)
	})
}

// listenAndServe starts the background tasks and the HTTP server, then waits
// for ctx to end and shuts everything down in order: new connections are
// refused and in-flight requests finish, agents are told to go away,
// background tasks stop. serve's deferred st.Close then flushes the store.
func (a *app) listenAndServe(ctx context.Context) error {
	// The status-page wrapper must sit outside every route: on a status-page
	// domain it lets through only that page's shell and public API. realIP
	// makes no routing decision, so it stays outermost and every handler
	// behind it, the public rate limit included, reads the real client
	// address from RemoteAddr.
	var root http.Handler = a.mux
	if a.statusPublic != nil {
		root = a.statusPublic.Wrap(root)
	}
	// No ReadTimeout or WriteTimeout: they would cut long-lived streams
	// (WebSocket, server-sent events).
	srv := &http.Server{
		// warnForwarded sits inside realIP: with no trusted proxy realIP
		// returns its next handler unchanged, so the original headers reach it.
		Handler:           realIP(warnForwarded(root, a.cfg.TrustedProxies, a.log), a.cfg.TrustedProxies),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       idleTimeout,
		ErrorLog:          slog.NewLogLogger(a.log.Handler(), slog.LevelWarn),
	}
	for _, fn := range a.onShutdown {
		srv.RegisterOnShutdown(fn)
	}
	if a.cfg.TLSCert != "" {
		// Load the key pair up front so a bad certificate fails the start
		// instead of the serve goroutine after "listening" was logged.
		cert, err := tls.LoadX509KeyPair(a.cfg.TLSCert, a.cfg.TLSKey)
		if err != nil {
			return fmt.Errorf("tls: %w", err)
		}
		srv.TLSConfig = &tls.Config{Certificates: []tls.Certificate{cert}}
	}
	ln, err := net.Listen("tcp", a.cfg.Listen)
	if err != nil {
		return err
	}

	taskCtx, stopTasks := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	for _, fn := range a.tasks {
		wg.Add(1)
		go func() {
			defer wg.Done()
			fn(taskCtx)
		}()
	}

	errc := make(chan error, 1)
	go func() {
		if srv.TLSConfig != nil {
			errc <- srv.ServeTLS(ln, "", "")
		} else {
			errc <- srv.Serve(ln)
		}
	}()
	a.log.Info("ovp-hub: listening", "addr", ln.Addr().String(), "version", meta.Version,
		"tls", a.cfg.TLSCert != "", "data_dir", a.cfg.DataDir)
	if (a.onListen == nil || a.onListen()) && a.afterSettle != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			a.afterSettle(taskCtx)
		}()
	}
	if testOnListen != nil {
		testOnListen(ln.Addr())
	}

	select {
	case err = <-errc:
	case <-ctx.Done():
		a.log.Info("ovp-hub: shutting down")
		err = nil
	}
	a.stopBegan = time.Now()
	// Shutdown closes the listener and waits for plain requests; upgraded
	// (hijacked) WebSocket connections are not tracked by it, so ing.Close
	// then tells agents to go away and waits for their handlers, whose
	// callbacks may still feed sinks backed by the background tasks.
	sctx, cancel := context.WithTimeout(context.Background(), shutdownGrace)
	if serr := srv.Shutdown(sctx); serr != nil {
		a.log.Warn("ovp-hub: in-flight requests did not finish in time; closing their connections",
			"grace", shutdownGrace, "err", serr)
		srv.Close()
	}
	cancel()
	a.ing.Close()
	stopTasks()
	wg.Wait()
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}
	return err
}
