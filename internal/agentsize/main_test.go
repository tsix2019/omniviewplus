package main

import (
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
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

// The release ships these 11 agents; the size check must build every one.
func TestTargetsMatchTheRelease(t *testing.T) {
	var got []string
	for _, tg := range repoBuild(t).targets() {
		got = append(got, tg.Name())
	}
	want := []string{
		"linux/amd64", "linux/arm64", "linux/armv7", "linux/386", "linux/riscv64", "linux/mipsle", "linux/mips",
		"windows/amd64", "windows/arm64",
		"darwin/amd64", "darwin/arm64",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("targets = %v\nwant      %v", got, want)
	}
}

func TestTargetEnvAndFile(t *testing.T) {
	for _, tg := range repoBuild(t).targets() {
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
		}
	}
}

// Decision D48: darwin, mips and mipsle may use 11 MiB; P5 user decision 2
// adds linux/amd64, and raises mips and mipsle to 12 MiB for the clients
// collector (decision P5-o); everything else 10 MiB.
func TestLimits(t *testing.T) {
	want := map[string]int64{
		"linux/amd64": 11534336, "linux/arm64": 10485760, "linux/armv7": 10485760, "linux/386": 10485760,
		"linux/riscv64": 10485760, "linux/mipsle": 12582912, "linux/mips": 12582912,
		"windows/amd64": 10485760, "windows/arm64": 10485760,
		"darwin/amd64": 11534336, "darwin/arm64": 11534336,
	}
	for _, tg := range repoBuild(t).targets() {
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
	for _, goos := range []string{"linux", "windows", "darwin"} {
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
