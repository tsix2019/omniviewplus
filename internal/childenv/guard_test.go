package childenv_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Every external command the agent (and the shared internal packages)
// starts gets an environment without OVP_* variables (phase 6 item 8;
// SECURITY.md, "Fixed external commands"). The guard is syntactic: in each
// non-test Go file under agent/ and internal/ it counts the commands created
// (exec.Command, exec.CommandContext) and the environments set from
// childenv.Scrub or from execx's childEnv, which wraps it; there must be at
// least as many of the second. internal/agentsize is a build tool that
// developers run and is exempt.
var (
	commandRe  = regexp.MustCompile(`\bexec\.Command(Context)?\(`)
	scrubbedRe = regexp.MustCompile(`\.Env\s*=\s*(childenv\.Scrub|childEnv)\(`)
)

func TestEveryCommandGetsAScrubbedEnvironment(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, top := range []string{"agent", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, top), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if d.IsDir() {
				if rel == "internal/agentsize" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") {
				return nil
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			cmds := len(commandRe.FindAllIndex(data, -1))
			if cmds == 0 {
				return nil
			}
			files = append(files, rel)
			if envs := len(scrubbedRe.FindAllIndex(data, -1)); envs < cmds {
				t.Errorf("%s creates %d command(s) but sets a scrubbed environment (childenv.Scrub) %d time(s)", rel, cmds, envs)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	// The files known to start commands when this guard was written; fewer
	// means the guard no longer looks where they are.
	for _, want := range []string{"agent/execx/execx.go", "agent/execx/stream.go", "agent/cmd/ovp-agent/service_unix.go",
		"agent/cmd/ovp-agent/service_windows.go", "agent/state/machineid_darwin.go", "internal/selfupdate/selfupdate.go"} {
		found := false
		for _, f := range files {
			found = found || f == want
		}
		if !found {
			t.Errorf("the guard did not see the commands of %s", want)
		}
	}
}
