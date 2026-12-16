package rcd

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
)

const cfg = "/usr/local/etc/ovp-agent/config.yaml"

func TestScript(t *testing.T) {
	s := Script("/opt/ovp-agent/ovp-agent", cfg, "ovp-agent", "ovp-agent")
	for _, l := range []string{
		"#!/bin/sh\n",
		"\n# PROVIDE: ovp_agent\n",
		"\n# REQUIRE: LOGIN NETWORKING\n",
		"\n# KEYWORD: shutdown\n",
		"\n. /etc/rc.subr\n",
		"\nname=\"ovp_agent\"\n",
		"\nrcvar=\"ovp_agent_enable\"\n",
		"\nload_rc_config $name\n",
		"\n: \"${ovp_agent_enable:=NO}\"\n",
		"\n: \"${ovp_agent_config:=" + cfg + "}\"\n",
		"\n: \"${ovp_agent_umask:=027}\"\n",
		"\npidfile=\"/var/run/${name}.pid\"\n",
		"\ncommand=\"/usr/sbin/daemon\"\n",
		"\ncommand_args=\"-r -R 5 -P ${pidfile} -u ovp-agent -S -T ovp-agent /opt/ovp-agent/ovp-agent run --config ${ovp_agent_config}\"\n",
		"\nrun_rc_command \"$1\"\n",
	} {
		if !strings.Contains(s, l) {
			t.Errorf("missing %q in:\n%s", l, s)
		}
	}
	if !strings.HasPrefix(s, "#!/bin/sh\n") || !strings.HasSuffix(s, "run_rc_command \"$1\"\n") {
		t.Errorf("script:\n%s", s)
	}
	// The config path appears once, as the rc.conf default.
	if strings.Count(s, cfg) != 1 {
		t.Errorf("config path count = %d", strings.Count(s, cfg))
	}
}

type host struct {
	cmds  []string
	files map[string]string
	modes map[string]os.FileMode
	fail  map[string]bool // command lines that fail
}

func (h *host) run(name string, args ...string) error {
	c := strings.Join(append([]string{name}, args...), " ")
	h.cmds = append(h.cmds, c)
	if h.fail[c] {
		return errors.New("failed")
	}
	return nil
}

func (h *host) write(p, content string, mode os.FileMode) error {
	if h.files == nil {
		h.files, h.modes = map[string]string{}, map[string]os.FileMode{}
	}
	h.files[p], h.modes[p] = content, mode
	return nil
}

func TestInstall(t *testing.T) {
	// A stop that fails (the service was not running) does not matter.
	h := &host{fail: map[string]bool{"service ovp_agent stop": true}}
	if err := (Service{}).Install(h.write, h.run, "/opt/ovp-agent/ovp-agent", cfg, "ovp-agent", "ovp-agent"); err != nil {
		t.Fatal(err)
	}
	if h.files[ScriptPath] != Script("/opt/ovp-agent/ovp-agent", cfg, "ovp-agent", "ovp-agent") || h.modes[ScriptPath] != 0o755 {
		t.Errorf("script %q mode %v", h.files[ScriptPath], h.modes[ScriptPath])
	}
	want := []string{"sysrc ovp_agent_enable=YES", "service ovp_agent stop", "service ovp_agent start"}
	if !slices.Equal(h.cmds, want) {
		t.Errorf("cmds = %q, want %q", h.cmds, want)
	}

	// A failing start or sysrc is an error.
	for _, c := range []string{"sysrc ovp_agent_enable=YES", "service ovp_agent start"} {
		h := &host{fail: map[string]bool{c: true}}
		if err := (Service{}).Install(h.write, h.run, "/opt/ovp-agent/ovp-agent", cfg, "ovp-agent", "ovp-agent"); err == nil {
			t.Errorf("%s failed, but Install returned nil", c)
		}
	}
}

func TestRemoveAndAddUser(t *testing.T) {
	h := &host{fail: map[string]bool{"service ovp_agent onestop": true}}
	(Service{}).Remove(h.run)
	if want := []string{"service ovp_agent onestop", "sysrc -x ovp_agent_enable"}; !slices.Equal(h.cmds, want) {
		t.Errorf("cmds = %q, want %q", h.cmds, want)
	}
	h = &host{}
	if err := (Service{}).AddUser(h.run, "ovp-agent"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"pw useradd -n ovp-agent -c OmniViewPlus agent -d /nonexistent -s /usr/sbin/nologin"}; !slices.Equal(h.cmds, want) {
		t.Errorf("cmds = %q, want %q", h.cmds, want)
	}
	if (Service{}).ScriptPath() != "/usr/local/etc/rc.d/ovp_agent" {
		t.Error("ScriptPath")
	}
}

func TestCheckStateDir(t *testing.T) {
	for _, c := range []struct{ dir, want string }{
		{"/var/db/ovp-agent", ""},
		{"/usr/local/etc/ovp-agent", ""},
		{"/var/db", "shared system directory"},
		{"/usr/local/etc", "shared system directory"},
		{"/usr/local/bin", "shared system directory"},
		{"/usr/local/sbin", "shared system directory"},
		{"/usr/local/libexec", "shared system directory"},
		{"/etc/rc.d", "rc(8) runs as root"},
		{"/etc/rc.d/ovp", "rc(8) runs as root"},
		{"/etc/rc.conf.d", "rc(8) runs as root"},
		{"/etc/rc.conf.d/ovp_agent", "rc(8) runs as root"},
		{"/usr/local/etc/rc.d", "rc(8) runs as root"},
		{"/usr/local/etc/rc.d/x", "rc(8) runs as root"},
		{"/usr/local/etc/rc.conf.d", "rc(8) runs as root"},
		{"/usr/local/etc/rc.conf.d/ovp_agent", "rc(8) runs as root"},
		{"/etc/rc.dx", ""}, // a prefix of the name only
	} {
		err := (Service{}).CheckStateDir(c.dir)
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: %v", c.dir, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: err = %v, want %q", c.dir, err, c.want)
		}
	}
}
