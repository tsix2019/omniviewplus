package main

import (
	"context"
	"testing"

	"github.com/tsix2019/omniviewplus/internal/updatecmd"
)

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
	t.Setenv("OVP_UPDATE_CHECK", "false")
	if code := runUpdate([]string{"--check"}); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
}

func TestRunUpdateRejectsUnknownFlag(t *testing.T) {
	t.Setenv("OVP_UPDATE_CHECK", "false")
	if code := runUpdate([]string{"--frobnicate"}); code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
}

func TestRunUpdateRejectsPositionalArgument(t *testing.T) {
	got := captureUpdate(t)
	if code := runUpdate([]string{"--check", "now"}); code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
	if len(*got) != 0 {
		t.Fatal("updatecmd.Run was called despite the stray argument")
	}
}

func TestRunUpdateGitHubMirror(t *testing.T) {
	t.Setenv("OVP_UPDATE_CHECK", "")
	for _, tc := range []struct {
		env  string
		args []string
		want string
	}{
		{"", nil, ""},
		{"https://env.example/gh/", nil, "https://env.example/gh/"},
		{"", []string{"--github-mirror", "https://flag.example/gh/"}, "https://flag.example/gh/"},
		{"https://env.example/gh/", []string{"--github-mirror=https://flag.example/gh/"}, "https://flag.example/gh/"},
	} {
		t.Setenv("OVP_GITHUB_MIRROR", tc.env)
		got := captureUpdate(t)
		if code := runUpdate(tc.args); code != 0 || len(*got) != 1 {
			t.Fatalf("env %q, args %v: exit %d, %d calls", tc.env, tc.args, code, len(*got))
		}
		o := (*got)[0]
		if o.GitHub.Mirror != tc.want {
			t.Errorf("env %q, args %v: Mirror = %q, want %q", tc.env, tc.args, o.GitHub.Mirror, tc.want)
		}
		if o.Binary != "ovp-agent" || !o.Enabled || o.ExePath == "" {
			t.Errorf("env %q, args %v: options %+v", tc.env, tc.args, o)
		}
	}
}
