// Command ovp-relay forwards OmniViewPlus alert notifications to APNs and
// FCM. Configuration comes from the environment; see deploy/RELAY.md.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/meta"
	"github.com/tsix2019/omniviewplus/relay"
)

// shutdownGrace bounds the graceful stop after SIGINT or SIGTERM.
const shutdownGrace = 10 * time.Second

func main() {
	if isVersion(os.Args[1:]) {
		fmt.Print(meta.VersionText("ovp-relay"))
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Getenv, os.Stderr, nil); err != nil {
		fmt.Fprintln(os.Stderr, "ovp-relay:", err)
		os.Exit(1)
	}
}

func isVersion(args []string) bool {
	return len(args) > 0 && (args[0] == "version" || args[0] == "--version")
}

// run serves until ctx is cancelled. ready, when not nil, receives the
// address the relay listens on. Credentials are loaded before it listens,
// so an unusable key stops it at startup.
func run(ctx context.Context, getenv func(string) string, logOut io.Writer, ready func(addr string)) error {
	log := slog.New(slog.NewJSONHandler(logOut, nil))
	cfg, err := relay.LoadConfig(getenv)
	if err != nil {
		return err
	}
	clk := clock.Real()
	senders, err := cfg.Senders(clk)
	if err != nil {
		return err
	}
	for _, p := range []string{relay.ProviderAPNs, relay.ProviderFCM} {
		if senders[p] == nil {
			log.Warn("provider not configured; its messages fail with provider_error", "provider", p)
		}
	}
	srv := relay.NewServer(relay.Options{Senders: senders, Clock: clk, Log: log, TrustedProxies: cfg.TrustedProxies})
	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return err
	}
	hs := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	log.Info("listening", "addr", ln.Addr().String(), "version", meta.Version, "trusted_proxies", len(cfg.TrustedProxies))
	if ready != nil {
		ready(ln.Addr().String())
	}
	errc := make(chan error, 1)
	go func() { errc <- hs.Serve(ln) }()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), shutdownGrace)
	defer cancel()
	if err := hs.Shutdown(shutdown); err != nil {
		return err
	}
	if err := <-errc; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
