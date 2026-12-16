package main

import (
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func repoBuild(t *testing.T) grBuild {
	t.Helper()
	raw, err := os.ReadFile("../../.goreleaser.yaml")
	if err != nil {
		t.Fatal(err)
	}
	b, err := agentBuild(raw)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// repoTargets returns the targets of every agent build of the repository's
// GoReleaser config, in the order the size check builds them.
func repoTargets(t *testing.T) []target {
	t.Helper()
	raw, err := os.ReadFile("../../.goreleaser.yaml")
	if err != nil {
		t.Fatal(err)
	}
	bs, err := agentBuilds(raw)
	if err != nil {
		t.Fatal(err)
	}
	var out []target
	for _, b := range bs {
		out = append(out, b.targets()...)
	}
	return out
}

// The release ships these 12 agents; the size check must build every one,
// including those of the separate agent-freebsd build (preflight A9).
func TestTargetsMatchTheRelease(t *testing.T) {
	var got []string
	for _, tg := range repoTargets(t) {
		got = append(got, tg.Name())
	}
	want := []string{
		"linux/amd64", "linux/arm64", "linux/armv7", "linux/386", "linux/riscv64", "linux/mipsle", "linux/mips",
		"windows/amd64", "windows/arm64",
		"darwin/amd64", "darwin/arm64",
		"freebsd/amd64",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("targets = %v\nwant      %v", got, want)
	}
}

func TestTargetEnvAndFile(t *testing.T) {
	for _, tg := range repoTargets(t) {
		env := strings.Join(tg.env(), " ")
		switch tg.Name() {
		case "linux/armv7":
			if env != "GOOS=linux GOARCH=arm GOARM=7" || tg.File() != "ovp-agent_linux_armv7" {
				t.Errorf("armv7: env %q file %q", env, tg.File())
			}
		case "linux/mipsle":
			if env != "GOOS=linux GOARCH=mipsle GOMIPS=softfloat" {
				t.Errorf("mipsle: env %q", env)
			}
		case "windows/arm64":
			if tg.File() != "ovp-agent_windows_arm64.exe" {
				t.Errorf("windows/arm64: file %q", tg.File())
			}
		case "freebsd/amd64":
			if env != "GOOS=freebsd GOARCH=amd64" || tg.File() != "ovp-agent_freebsd_amd64" {
				t.Errorf("freebsd/amd64: env %q file %q", env, tg.File())
			}
		}
	}
}

// Decision D48: darwin, mips and mipsle may use 11 MiB; P5 user decision 2
// adds linux/amd64, and raises mips and mipsle to 12 MiB for the clients
// collector (decision P5-o); everything else 10 MiB, freebsd/amd64 included
// (p5-03 Task 15: 10,055,852 bytes measured, so it fits).
func TestLimits(t *testing.T) {
	want := map[string]int64{
		"linux/amd64": 11534336, "linux/arm64": 10485760, "linux/armv7": 10485760, "linux/386": 10485760,
		"linux/riscv64": 10485760, "linux/mipsle": 12582912, "linux/mips": 12582912,
		"windows/amd64": 10485760, "windows/arm64": 10485760,
		"darwin/amd64": 11534336, "darwin/arm64": 11534336,
		"freebsd/amd64": 10485760,
	}
	for _, tg := range repoTargets(t) {
		if got := tg.Limit(); got != want[tg.Name()] {
			t.Errorf("%s: limit %d, want %d", tg.Name(), got, want[tg.Name()])
		}
	}
}

func TestBuildFlagsComeFromTheConfig(t *testing.T) {
	b := repoBuild(t)
	if !reflect.DeepEqual(b.Flags, []string{"-trimpath"}) || b.Main != "./agent/cmd/ovp-agent" {
		t.Fatalf("flags %v main %q", b.Flags, b.Main)
	}
	if !reflect.DeepEqual(b.Env, []string{"CGO_ENABLED=0"}) {
		t.Fatalf("env %v", b.Env)
	}
	ld := b.ldflags()
	if !strings.HasPrefix(ld, "-s -w ") || strings.Contains(ld, "{{") ||
		!strings.Contains(ld, "-X github.com/tsix2019/omniviewplus/proto/meta.Version=0000000000") {
		t.Fatalf("ldflags %q", ld)
	}
}

// Every agent-* build (agent-freebsd) must build the agent exactly as the
// agent build does: same main package, environment, flags, ldflags (decision
// D46: byte-identical re-runs, so the commit date, never the build date) and
// post hook (it bundles the binary into build/agents).
func TestAgentBuildsShareTheAgentSettings(t *testing.T) {
	raw, err := os.ReadFile("../../.goreleaser.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		Builds []struct {
			ID      string         `yaml:"id"`
			Main    string         `yaml:"main"`
			Binary  string         `yaml:"binary"`
			Env     []string       `yaml:"env"`
			Flags   []string       `yaml:"flags"`
			Ldflags []string       `yaml:"ldflags"`
			Hooks   map[string]any `yaml:"hooks"`
		} `yaml:"builds"`
	}
	if err := yaml.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	base := -1
	for i, b := range c.Builds {
		if b.ID == "agent" {
			base = i
		}
	}
	if base < 0 {
		t.Fatal("no agent build")
	}
	a := c.Builds[base]
	if a.Hooks == nil || !strings.Contains(strings.Join(a.Ldflags, " "), "meta.Date={{ slice .CommitDate 0 10 }}") {
		t.Fatalf("agent build: hooks %v ldflags %v", a.Hooks, a.Ldflags)
	}
	others := 0
	for _, b := range c.Builds {
		if !strings.HasPrefix(b.ID, "agent-") {
			continue
		}
		others++
		if b.Main != a.Main || b.Binary != a.Binary || !reflect.DeepEqual(b.Env, a.Env) || !reflect.DeepEqual(b.Flags, a.Flags) ||
			!reflect.DeepEqual(b.Ldflags, a.Ldflags) || !reflect.DeepEqual(b.Hooks, a.Hooks) {
			t.Errorf("build %s differs from the agent build:\n%+v\nwant\n%+v", b.ID, b, a)
		}
	}
	if others != 1 {
		t.Errorf("%d agent-* builds, want 1 (agent-freebsd)", others)
	}
}

func TestAgentBuildsSkipsOtherBuilds(t *testing.T) {
	bs, err := agentBuilds([]byte("builds:\n  - id: hub\n  - id: agent\n  - id: agentx\n  - id: agent-freebsd\n"))
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, b := range bs {
		ids = append(ids, b.ID)
	}
	if want := []string{"agent", "agent-freebsd"}; !reflect.DeepEqual(ids, want) {
		t.Errorf("ids = %v, want %v", ids, want)
	}
	if _, err := agentBuilds([]byte("builds:\n  - id: agent-freebsd\n")); err == nil {
		t.Error("want an error without the agent build")
	}
}

func TestIgnoreMatchesOptionalFields(t *testing.T) {
	b := grBuild{
		Goos: []string{"linux"}, Goarch: []string{"arm", "mips"}, Goarm: []string{"6", "7"}, Gomips: []string{"hardfloat", "softfloat"},
		Ignore: []grIgnore{{Goos: "linux", Goarch: "arm", Goarm: "6"}, {Goarch: "mips", Gomips: "hardfloat"}},
	}
	var got []string
	for _, tg := range b.targets() {
		got = append(got, tg.Name()+"/"+tg.GOMIPS)
	}
	if want := []string{"linux/armv7/", "linux/mips/softfloat"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("targets = %v, want %v", got, want)
	}
}

func TestNoAgentBuild(t *testing.T) {
	if _, err := agentBuild([]byte("builds:\n  - id: hub\n")); err == nil {
		t.Fatal("want an error without an agent build")
	}
}

// The release binaries must not link the testing package: it costs size on
// every target, and only test code should ever reach the test hooks.
func TestReleaseBinariesDoNotLinkTesting(t *testing.T) {
	if testing.Short() {
		t.Skip("runs go list")
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go tool not found in PATH")
	}
	for _, goos := range []string{"linux", "windows", "darwin", "freebsd"} {
		for _, args := range [][]string{
			{"list", "-deps", "../../agent/cmd/ovp-agent"},
			{"list", "-tags", "nowebui", "-deps", "../../hub/cmd/ovp-hub"},
		} {
			cmd := exec.Command(goBin, args...)
			cmd.Env = append(os.Environ(), "GOOS="+goos, "GOARCH=amd64")
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("go %v: %v\n%s", args, err, out)
			}
			for _, dep := range strings.Fields(string(out)) {
				if dep == "testing" {
					t.Errorf("GOOS=%s go %s: links the testing package", goos, strings.Join(args, " "))
				}
			}
		}
	}
}
