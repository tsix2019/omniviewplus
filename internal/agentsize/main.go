// Command agentsize builds the agent for every target GoReleaser releases and
// checks each binary against the size limit of acceptance criterion 4.
//
//	go run ./internal/agentsize [-config .goreleaser.yaml] [-out DIR]
//
// The target list, flags and ldflags come from the "agent" build of the
// GoReleaser config and from every "agent-*" build (agent-freebsd, kept
// separate so that the package managers, which select ids: [agent], do not
// pick it up), so CI checks exactly what a release ships. Template
// values in ldflags ({{ .Version }} and the like) are replaced by a fixed
// ten-character stand-in, close to the length of the real values.
//
// Limits: 12 MiB for linux/mips and linux/mipsle (their code is larger:
// 11 MiB in decision D48, raised under P5 user decision 2 when the phase-5
// clients collector made them outgrow it, decision P5-o); 11 MiB for darwin,
// a desktop target (decision D48), and for linux/amd64, a PC and server
// target that outgrew 10 MiB with the phase-5 system logs (P5 user decision
// 2); 10 MiB for every other target, which includes the small-flash routers
// and NAS devices the limit is for, and freebsd/amd64 (10,055,852 bytes
// when it was added in p5-03 Task 15).
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	mib        = 1 << 20
	limitSmall = 10 * mib // 10,485,760
	limitLarge = 11 * mib // 11,534,336
	limitMIPS  = 12 * mib // 12,582,912
)

// grConfig is the part of .goreleaser.yaml this command reads.
type grConfig struct {
	Builds []grBuild `yaml:"builds"`
}

type grBuild struct {
	ID      string     `yaml:"id"`
	Main    string     `yaml:"main"`
	Env     []string   `yaml:"env"`
	Flags   []string   `yaml:"flags"`
	Ldflags []string   `yaml:"ldflags"`
	Goos    []string   `yaml:"goos"`
	Goarch  []string   `yaml:"goarch"`
	Goarm   []string   `yaml:"goarm"`
	Gomips  []string   `yaml:"gomips"`
	Ignore  []grIgnore `yaml:"ignore"`
}

type grIgnore struct {
	Goos   string `yaml:"goos"`
	Goarch string `yaml:"goarch"`
	Goarm  string `yaml:"goarm"`
	Gomips string `yaml:"gomips"`
}

// target is one agent binary of a release.
type target struct {
	GOOS, GOARCH, GOARM, GOMIPS string
}

// Name is the target as the table prints it: linux/armv7, windows/amd64.
func (t target) Name() string {
	if t.GOARCH == "arm" {
		return t.GOOS + "/armv" + t.GOARM
	}
	return t.GOOS + "/" + t.GOARCH
}

// File is the name of the built binary.
func (t target) File() string {
	f := "ovp-agent_" + strings.ReplaceAll(t.Name(), "/", "_")
	if t.GOOS == "windows" {
		f += ".exe"
	}
	return f
}

// Limit is the largest size the target's agent may have (see the package doc).
func (t target) Limit() int64 {
	switch {
	case t.GOARCH == "mips", t.GOARCH == "mipsle":
		return limitMIPS
	case t.GOOS == "darwin", t.GOOS == "linux" && t.GOARCH == "amd64":
		return limitLarge
	default:
		return limitSmall
	}
}

func (t target) env() []string {
	env := []string{"GOOS=" + t.GOOS, "GOARCH=" + t.GOARCH}
	if t.GOARM != "" {
		env = append(env, "GOARM="+t.GOARM)
	}
	if t.GOMIPS != "" {
		env = append(env, "GOMIPS="+t.GOMIPS)
	}
	return env
}

// agentBuild returns the build with id "agent".
func agentBuild(raw []byte) (grBuild, error) {
	var c grConfig
	if err := yaml.Unmarshal(raw, &c); err != nil {
		return grBuild{}, err
	}
	for _, b := range c.Builds {
		if b.ID == "agent" {
			return b, nil
		}
	}
	return grBuild{}, errors.New("no build with id \"agent\"")
}

// agentBuilds returns the build with id "agent" followed by every build
// whose id starts with "agent-", in file order. The "agent" build must exist.
func agentBuilds(raw []byte) ([]grBuild, error) {
	var c grConfig
	if err := yaml.Unmarshal(raw, &c); err != nil {
		return nil, err
	}
	var base []grBuild
	var more []grBuild
	for _, b := range c.Builds {
		switch {
		case b.ID == "agent":
			base = append(base, b)
		case strings.HasPrefix(b.ID, "agent-"):
			more = append(more, b)
		}
	}
	if len(base) == 0 {
		return nil, errors.New("no build with id \"agent\"")
	}
	return append(base, more...), nil
}

// targets expands the build matrix the way GoReleaser does: every goos and
// goarch pair, one target per goarm for arm and per gomips for mips and
// mipsle, minus the ignored combinations.
func (b grBuild) targets() []target {
	var out []target
	for _, goos := range b.Goos {
		for _, goarch := range b.Goarch {
			variants := []target{{GOOS: goos, GOARCH: goarch}}
			switch goarch {
			case "arm":
				variants = nil
				for _, v := range b.Goarm {
					variants = append(variants, target{GOOS: goos, GOARCH: goarch, GOARM: v})
				}
			case "mips", "mipsle", "mips64", "mips64le":
				variants = nil
				for _, v := range b.Gomips {
					variants = append(variants, target{GOOS: goos, GOARCH: goarch, GOMIPS: v})
				}
			}
			for _, t := range variants {
				if !b.ignored(t) {
					out = append(out, t)
				}
			}
		}
	}
	return out
}

func (b grBuild) ignored(t target) bool {
	for _, ig := range b.Ignore {
		if (ig.Goos == "" || ig.Goos == t.GOOS) && (ig.Goarch == "" || ig.Goarch == t.GOARCH) &&
			(ig.Goarm == "" || ig.Goarm == t.GOARM) && (ig.Gomips == "" || ig.Gomips == t.GOMIPS) {
			return true
		}
	}
	return false
}

var templateRE = regexp.MustCompile(`\{\{[^}]*\}\}`)

// ldflags joins the build's ldflags with every template value replaced by a
// fixed stand-in.
func (b grBuild) ldflags() string {
	parts := make([]string, 0, len(b.Ldflags))
	for _, f := range b.Ldflags {
		parts = append(parts, templateRE.ReplaceAllString(f, "0000000000"))
	}
	return strings.Join(parts, " ")
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("agentsize", flag.ContinueOnError)
	fs.SetOutput(stderr)
	config := fs.String("config", ".goreleaser.yaml", "GoReleaser config to read the agent builds from")
	out := fs.String("out", "build/agentsize", "directory for the built binaries")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	raw, err := os.ReadFile(*config)
	if err != nil {
		fmt.Fprintln(stderr, "agentsize:", err)
		return 1
	}
	builds, err := agentBuilds(raw)
	if err != nil {
		fmt.Fprintf(stderr, "agentsize: %s: %v\n", *config, err)
		return 1
	}
	// Each target keeps the build it comes from: its flags and ldflags.
	type job struct {
		b grBuild
		t target
	}
	var jobs []job
	for _, b := range builds {
		ts := b.targets()
		if len(ts) == 0 {
			fmt.Fprintf(stderr, "agentsize: %s: the %s build has no targets\n", *config, b.ID)
			return 1
		}
		for _, t := range ts {
			jobs = append(jobs, job{b, t})
		}
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		fmt.Fprintln(stderr, "agentsize:", err)
		return 1
	}
	fmt.Fprintf(stdout, "%-16s %12s %12s %10s\n", "target", "bytes", "limit", "headroom")
	failed := 0
	for _, j := range jobs {
		b, t := j.b, j.t
		path := filepath.Join(*out, t.File())
		cmdArgs := append([]string{"build"}, b.Flags...)
		cmdArgs = append(cmdArgs, "-ldflags", b.ldflags(), "-o", path, b.Main)
		cmd := exec.Command("go", cmdArgs...)
		cmd.Env = append(append(os.Environ(), b.Env...), t.env()...)
		cmd.Stdout, cmd.Stderr = stderr, stderr
		if err := cmd.Run(); err != nil {
			fmt.Fprintf(stderr, "agentsize: build %s: %v\n", t.Name(), err)
			return 1
		}
		fi, err := os.Stat(path)
		if err != nil {
			fmt.Fprintln(stderr, "agentsize:", err)
			return 1
		}
		mark := ""
		if fi.Size() > t.Limit() {
			mark = "  OVER"
			failed++
		}
		fmt.Fprintf(stdout, "%-16s %12d %12d %10d%s\n", t.Name(), fi.Size(), t.Limit(), t.Limit()-fi.Size(), mark)
	}
	if failed > 0 {
		fmt.Fprintf(stderr, "agentsize: %d of %d targets are over their size limit\n", failed, len(jobs))
		return 1
	}
	fmt.Fprintf(stdout, "all %d agent targets are within their size limits\n", len(jobs))
	return 0
}
