package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/agent/collector"
	"github.com/tsix2019/omniviewplus/agent/config"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/meta"
)

// capture redirects the package's stdout and stderr for one test.
func capture(t *testing.T) (out, errOut *bytes.Buffer) {
	t.Helper()
	out, errOut = &bytes.Buffer{}, &bytes.Buffer{}
	origOut, origErr := stdout, stderr
	stdout, stderr = out, errOut
	t.Cleanup(func() { stdout, stderr = origOut, origErr })
	return out, errOut
}

func TestVersionCommand(t *testing.T) {
	out, _ := capture(t)
	if code := dispatch([]string{"version"}); code != 0 {
		t.Fatalf("exit code %d", code)
	}
	if out.String() != meta.VersionText("ovp-agent") {
		t.Errorf("version output:\n%s\nwant:\n%s", out, meta.VersionText("ovp-agent"))
	}
	// internal/selfupdate looks for the version as a separate word.
	if fields := strings.Fields(out.String()); len(fields) < 2 || fields[0] != "ovp-agent" || fields[1] != meta.Version {
		t.Errorf("version output must start with \"ovp-agent %s\": %q", meta.Version, out)
	}
}

func TestUnknownCommand(t *testing.T) {
	_, errOut := capture(t)
	if code := dispatch([]string{"frobnicate"}); code != 2 {
		t.Errorf("exit code %d, want 2", code)
	}
	if !strings.Contains(errOut.String(), `unknown command "frobnicate"`) || !strings.Contains(errOut.String(), "Commands:") {
		t.Errorf("stderr = %q", errOut)
	}
}

func TestHelpListsCommands(t *testing.T) {
	out, _ := capture(t)
	if code := dispatch([]string{"help"}); code != 0 {
		t.Errorf("exit code %d", code)
	}
	for _, name := range []string{"version", "diagnose"} {
		if !strings.Contains(out.String(), "  "+name) {
			t.Errorf("help does not list %q:\n%s", name, out)
		}
	}
}

func TestDiagnosePrintsSamplesAndInventory(t *testing.T) {
	resetDeep(t)
	out, _ := capture(t)
	// diagnose hands this fake clock to the process-wide v0.2 collectors.
	// resetDeep restores the options afterwards, and every SetDeepOptions
	// call starts the collectors' refresh intervals over, so the fake time
	// cannot hold back refreshes in tests that run before or after this one.
	clk := clock.NewFake(time.Unix(1_800_000_000, 0))
	done := make(chan int, 1)
	go func() { done <- diagnose(context.Background(), out, &config.Config{Collectors: "all,-nosuch"}, clk) }()

	clk.BlockUntil(1) // diagnose waits one second between its two readings
	clk.Advance(time.Second)
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("exit code %d", code)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("diagnose did not finish")
	}
	for _, want := range []string{
		"ovp-agent " + meta.Version,
		"collectors: ",
		"host",
		`unknown collectors in "all,-nosuch": nosuch`,
		"unsupported metrics on this platform: ",
		"mem.total",
		"hardware inventory:",
		`"cpu"`,
		"network addresses:",
		// v0.2: every new collector has a status line, and the capabilities close the output.
		"collector status:",
		"\n  sensors ", "\n  gpu ", "\n  smart ", "\n  pools ", "\n  containers ", "\n  services ",
		// v0.5: the build flavour.
		buildLine(),
		"\ncapabilities: ",
		"probe.dns", "probe.tls", // probe kinds, as in the Hello
		// phase 5: the system log line follows the capabilities (off by default).
		"\nsystem logs: disabled (set OVP_SYSTEM_LOGS=true to enable)\n",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("diagnose output lacks %q:\n%s", want, out)
		}
	}
	// v0.5: the router collector has a status line on every platform,
	// unless it was left out with -tags ovp_no_router.
	if len(collector.Unknown("router")) == 0 && !strings.Contains(out.String(), "\n  router ") {
		t.Errorf("diagnose output lacks the router collector:\n%s", out)
	}
	// phase 5: so has the clients collector (preflight A14).
	if len(collector.Unknown("clients")) == 0 && !strings.Contains(out.String(), "\n  clients ") {
		t.Errorf("diagnose output lacks the clients collector:\n%s", out)
	}
}

// buildLine is the "build:" line diagnose prints for this test binary.
func buildLine() string {
	if collector.Lite() {
		return "\nbuild:      lite\n"
	}
	return "\nbuild:      full\n"
}
