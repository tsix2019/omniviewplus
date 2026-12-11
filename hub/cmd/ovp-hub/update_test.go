package main

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/internal/updatecmd"
)

// updateArgs runs runUpdate with the machine's OVP_* variables ignored and a
// fresh data directory, followed by args.
func updateArgs(t *testing.T, args ...string) int {
	t.Helper()
	isolateEnv(t)
	return runUpdate(context.Background(), append([]string{"--data-dir", t.TempDir()}, args...), io.Discard, io.Discard)
}

// captureUpdate replaces updatecmd.Run and returns the options it received.
func captureUpdate(t *testing.T) *[]updatecmd.Options {
	t.Helper()
	var got []updatecmd.Options
	old := updateRun
	updateRun = func(_ context.Context, o updatecmd.Options) int {
		got = append(got, o)
		return 0
	}
	t.Cleanup(func() { updateRun = old })
	return &got
}

// With update checks disabled the command must stop before any network use.
func TestRunUpdateDisabled(t *testing.T) {
	if code := updateArgs(t, "--update-check=false", "--check"); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
}

func TestRunUpdateRejectsUnknownFlag(t *testing.T) {
	if code := updateArgs(t, "--update-check=false", "--frobnicate"); code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
}

func TestRunUpdateRejectsPositionalArgument(t *testing.T) {
	got := captureUpdate(t)
	if code := updateArgs(t, "--update-check=false", "now"); code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
	if len(*got) != 0 {
		t.Fatal("updatecmd.Run was called despite the stray argument")
	}
}

func TestRunUpdateCheckFlag(t *testing.T) {
	for _, tc := range []struct {
		args  []string
		check bool
	}{
		{nil, false},
		{[]string{"--check"}, true},
		{[]string{"-check"}, true},
		{[]string{"--check=true"}, true},
		{[]string{"--check=false"}, false},
		{[]string{"-check=1"}, true},
	} {
		got := captureUpdate(t)
		if code := updateArgs(t, tc.args...); code != 0 || len(*got) != 1 {
			t.Fatalf("%v: exit %d, %d calls", tc.args, code, len(*got))
		}
		o := (*got)[0]
		if o.CheckOnly != tc.check || !o.Enabled || o.Binary != "ovp-hub" || o.ExePath == "" {
			t.Errorf("%v: options %+v; want CheckOnly %v", tc.args, o, tc.check)
		}
	}

	got := captureUpdate(t)
	if code := updateArgs(t, "--check=maybe"); code != 2 || len(*got) != 0 {
		t.Fatalf("--check=maybe: exit %d, %d calls; want 2, 0", code, len(*got))
	}
}

func TestRunUpdatePassesConfiguredMirror(t *testing.T) {
	got := captureUpdate(t)
	if code := updateArgs(t, "--github-mirror", "https://mirror.example/gh/"); code != 0 || len(*got) != 1 {
		t.Fatalf("exit %d, %d calls", code, len(*got))
	}
	if m := (*got)[0].GitHub.Mirror; m != "https://mirror.example/gh/" {
		t.Errorf("Mirror = %q", m)
	}
}

func TestRunUpdateHelp(t *testing.T) {
	isolateEnv(t)
	var out bytes.Buffer
	if code := runUpdate(context.Background(), []string{"--help"}, &out, io.Discard); code != 0 {
		t.Fatalf("exit %d, want 0", code)
	}
	for _, want := range []string{"ovp-hub update [--check]", "--check", "--data-dir"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("help lacks %q:\n%s", want, out.String())
		}
	}
	code, stdout, _ := runCmd(t, "help")
	if code != 0 || !strings.Contains(stdout, "ovp-hub update [--check]") {
		t.Errorf("ovp-hub help does not document update --check:\n%s", stdout)
	}
}
