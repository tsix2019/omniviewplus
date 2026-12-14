package helm

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// extraEnv can't set what the chart or the image sets (re-review minor 2),
// and the secret rule is packaging/nas's: *_FILE names hold paths (minor 1).
func TestExtraEnvRules(t *testing.T) {
	agent := []string{"--set", "agent.enabled=true", "--set", "agent.existingSecret=s"}
	for _, list := range []string{"hub.extraEnv", "agent.extraEnv"} {
		for _, name := range []string{"OVP_HUB", "OVP_ENROLL_TOKEN", "OVP_PUBLIC_URL", "OVP_TRUSTED_PROXIES",
			"OVP_INSTALL_TYPE", "OVP_STATE_DIR", "OVP_DATA_DIR", "OVP_LISTEN", "HOST_ROOT", "HOST_PROC", "HOST_VAR", "host_etc", "ovp_hub"} {
			refuse(t, list+": "+name+" is set by the chart or the image", "", append(slices.Clone(agent),
				"--set", list+"[0].name="+name, "--set", list+"[0].value=https://u:p@h")...)
		}
		// Paths are not secrets.
		for _, name := range []string{"OVP_TLS_KEY", "OVP_TLS_CERT", "OVP_TOKEN_FILE", "OVP_MASTER_KEY_FILE", "OVP_REPORT_INTERVAL"} {
			render(t, append(slices.Clone(agent), "--set", list+"[0].name="+name, "--set", list+"[0].value=/certs/x")...)
		}
		for _, name := range []string{"OVP_MASTER_KEY", "OVP_TOKEN", "OVP_BACKUP_S3_ACCESS_KEY", "MY_SECRET", "DB_PASSWORD", "PRIVATE_X"} {
			refuse(t, list+": "+name+" holds a secret", "supersecret", append(slices.Clone(agent),
				"--set", list+"[0].name="+name, "--set", list+"[0].value=supersecret")...)
		}
	}
}

// Images can be pinned by digest (re-review minor 4), strictly validated.
func TestImageDigest(t *testing.T) {
	digest := "sha256:" + strings.Repeat("0123456789abcdef", 4)
	ms := render(t, "--set", "hub.image.digest="+digest, "--set", "agent.image.digest="+digest,
		"--set", "agent.enabled=true", "--set", "agent.existingSecret=s", "--set", "hub.image.tag=0.5.0")
	if got := one(t, ms, "StatefulSet").Spec.Template.Spec.Containers[0].Image; got != hubImage+"@"+digest {
		t.Errorf("hub image %q, want %s@%s", got, hubImage, digest)
	}
	p := one(t, ms, "DaemonSet").Spec.Template.Spec
	for _, c := range append(slices.Clone(p.InitContainers), p.Containers...) {
		if c.Image != agentImage+"@"+digest {
			t.Errorf("container %s image %q, want %s@%s", c.Name, c.Image, agentImage, digest)
		}
	}
	for _, bad := range []string{"sha256:abc", "sha512:" + strings.Repeat("ab", 64), "sha256:" + strings.Repeat("A", 64), digest + "\nhostIPC: true", "latest"} {
		refuse(t, "hub.image.digest must be a digest", "", "--set-string", "hub.image.digest="+bad)
	}
}

// --set-file with a token file that ends in a newline works (re-review
// minor 5); only one newline is trimmed. The paths use forward slashes:
// helm reads a backslash in a --set value as an escape, so a Windows path
// would lose its separators.
func TestEnrollTokenFromFile(t *testing.T) {
	dir := filepath.ToSlash(t.TempDir())
	one1 := dir + "/one"
	two := dir + "/two"
	os.WriteFile(one1, []byte(testToken+"\n"), 0o600)
	os.WriteFile(two, []byte(testToken+"\n\n"), 0o600)
	ms := render(t, "--set", "agent.enabled=true", "--set-file", "agent.enrollToken="+one1)
	if got := one(t, ms, "Secret").StringData["enroll-token"]; got != testToken {
		t.Errorf("the Secret holds %q, want the token without the newline", got)
	}
	refuse(t, "agent.enrollToken must be an enrollment token", testToken, "--set", "agent.enabled=true", "--set-file", "agent.enrollToken="+two)
	refuse(t, "agent.enabled needs an enrollment token", "", "--set", "agent.enabled=true", "--set-string", "agent.enrollToken=\n")
}

// The init container's script fails closed (re-review minor 6): it takes
// over only a directory it can list and that is empty, and leaves one that
// is already 10001's alone. It runs here with fake stat, ls, chmod and chown.
func TestStateScript(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX sh")
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh not found")
	}
	for _, c := range []struct {
		name, owner, ls string
		lsFails, ok     bool
		changed         bool
	}{
		{"new directory", "0:0", "", false, true, true},
		{"already the agent's", "10001:10001", "state.json", false, true, false},
		{"not empty", "0:0", "state.json", false, false, false},
		{"cannot list", "0:0", "", true, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			log := filepath.Join(dir, "log")
			fake := func(name, body string) {
				os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755)
			}
			fake("stat", "echo '"+c.owner+"'")
			if c.lsFails {
				fake("ls", "echo 'ls: cannot open directory' >&2; exit 2")
			} else {
				fake("ls", "printf '%s' '"+c.ls+"'")
			}
			fake("chmod", `echo "chmod $*" >>"`+log+`"`)
			fake("chown", `echo "chown $*" >>"`+log+`"`)
			cmd := exec.Command(sh, "-c", agentStateScript)
			cmd.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"))
			out, err := cmd.CombinedOutput()
			if (err == nil) != c.ok {
				t.Errorf("err = %v, want success %v\n%s", err, c.ok, out)
			}
			calls, _ := os.ReadFile(log)
			want := ""
			if c.changed {
				want = "chmod 0700 /var/lib/ovp-agent\nchown 10001:10001 /var/lib/ovp-agent\n"
			}
			if string(calls) != want {
				t.Errorf("calls %q, want %q", calls, want)
			}
		})
	}
}
