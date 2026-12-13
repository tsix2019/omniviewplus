package nas

import (
	"encoding/xml"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
)

// Unraid Community Applications templates (plan 3 Task 6). The tests parse
// both templates, turn each into the docker run options that Unraid's Docker
// manager (dockerMan) builds from it, and run the shared container checks
// (checkHub, checkAgent) on the result, so the templates follow decision
// P3-g like every Compose file. unraidAllowed lists the only differences.

type unraidConfig struct {
	Name        string `xml:"Name,attr"`
	Target      string `xml:"Target,attr"`
	Default     string `xml:"Default,attr"`
	Mode        string `xml:"Mode,attr"`
	Description string `xml:"Description,attr"`
	Type        string `xml:"Type,attr"`
	Display     string `xml:"Display,attr"`
	Required    string `xml:"Required,attr"`
	Mask        string `xml:"Mask,attr"`
	Value       string `xml:",chardata"`
}

type unraidTemplate struct {
	XMLName     xml.Name       `xml:"Container"`
	Version     string         `xml:"version,attr"`
	Name        string         `xml:"Name"`
	Repository  string         `xml:"Repository"`
	Network     string         `xml:"Network"`
	Privileged  string         `xml:"Privileged"`
	Support     string         `xml:"Support"`
	Project     string         `xml:"Project"`
	Overview    string         `xml:"Overview"`
	Category    string         `xml:"Category"`
	WebUI       string         `xml:"WebUI"`
	TemplateURL string         `xml:"TemplateURL"`
	Icon        string         `xml:"Icon"`
	ExtraParams string         `xml:"ExtraParams"`
	PostArgs    string         `xml:"PostArgs"`
	Requires    string         `xml:"Requires"`
	License     string         `xml:"License"`
	Configs     []unraidConfig `xml:"Config"`
}

// rawBase is where Unraid and the other catalogs fetch files of this
// repository from (template URLs and icons).
const rawBase = "https://raw.githubusercontent.com/tsix2019/omniviewplus/main/"

// unraidPathModes are the access modes dockerMan accepts for a Path. Its
// xmlToVar() replaces any other value with "rw" without a warning, so a
// template with "ro,rslave" would mount the host read-write
// (unraid/webgui emhttp/plugins/dynamix.docker.manager/include/Helpers.php,
// checked 2026-12-13).
var unraidPathModes = []string{"rw", "rw,slave", "rw,shared", "ro", "ro,slave", "ro,shared"}

// unraidAllowed lists, per template, the only ways in which the docker run
// options of an Unraid template may differ from the shared container model.
// Each listed volume is replaced by its shared equivalent (or, when the
// equivalent is "", dropped) before checkHub/checkAgent run; anything else
// must pass them unchanged. The user must be exactly the listed one.
//
// Hub:
//   - user 99:100 (nobody:users): dockerMan creates a missing appdata folder
//     with owner 99:100, and the image's user 10001 could not write to it.
//     The hub has its own network and PID namespace, so sharing UID 99 with
//     other workloads only matters for its folder (the template says to keep
//     the appdata share private).
//   - the appdata bind mount on /data: Unraid keeps container data in an
//     appdata folder. A bind mount of that folder grants no privilege.
//
// Agent (decision P3-y): the image's user 10001, never 99:100, because with
// the host PID namespace UID 99 could read and signal the processes of every
// nobody:users container.
//   - the state is the named volume omniviewplus-agent-state: dockerMan
//     passes a host value that is not a path to docker run unchanged, so
//     Docker creates a named volume and gives it the image's user. dockerMan
//     only adds the mode, which a named volume ignores.
//   - "/:/host/root:ro" without rslave: dockerMan has no rslave mode (see
//     unraidPathModes), and "ro,slave" needs / to be a shared or slave mount
//     in Docker's mount namespace, which is not verified on Unraid.
//   - "/mnt:/host/root/mnt:ro,slave" in addition: Unraid makes /mnt rshared
//     (rc.local), so disks and shares mounted under /mnt later still show up.
//     It only adds a read-only view of a subtree the root mount already shows.
var unraidAllowed = map[string]struct {
	user    string
	volumes map[string]string
}{
	"omniviewplus-hub.xml": {
		user: "99:100",
		volumes: map[string]string{
			"/mnt/user/appdata/omniviewplus-hub:/data:rw": "unraid-appdata:/data",
		},
	},
	"omniviewplus-agent.xml": {
		user: "",
		volumes: map[string]string{
			"omniviewplus-agent-state:/var/lib/ovp-agent:rw": "omniviewplus-agent-state:/var/lib/ovp-agent",
			"/:/host/root:ro":              "/:/host/root:ro,rslave",
			"/mnt:/host/root/mnt:ro,slave": "",
		},
	},
}

func loadUnraid(t *testing.T, file string) (unraidTemplate, map[string]unraidConfig) {
	t.Helper()
	raw := readRepoFile(t, "packaging/unraid/"+file)
	var tpl unraidTemplate
	if err := xml.Unmarshal(raw, &tpl); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	if tokenShape.Match(raw) {
		t.Errorf("%s: contains something that looks like a token", file)
	}
	byTarget := map[string]unraidConfig{}
	for _, c := range tpl.Configs {
		switch c.Type {
		case "Port", "Path", "Variable":
		default:
			t.Errorf("%s: %s has Type %q", file, c.Name, c.Type)
		}
		if c.Required != "true" && c.Required != "false" || c.Mask != "true" && c.Mask != "false" {
			t.Errorf("%s: %s: Required/Mask must be true or false", file, c.Name)
		}
		switch c.Display {
		case "always", "always-hide", "advanced", "advanced-hide":
		default:
			t.Errorf("%s: %s: Display %q", file, c.Name, c.Display)
		}
		if c.Type == "Path" && !slices.Contains(unraidPathModes, c.Mode) {
			t.Errorf("%s: %s: Mode %q is not one of %v; dockerMan would mount it read-write", file, c.Name, c.Mode, unraidPathModes)
		}
		if c.Type == "Port" && c.Mode != "tcp" && c.Mode != "udp" {
			t.Errorf("%s: %s: port Mode %q", file, c.Name, c.Mode)
		}
		if _, dup := byTarget[c.Target]; dup || c.Target == "" {
			t.Errorf("%s: %s: Target %q is empty or used twice", file, c.Name, c.Target)
		}
		if c.Type == "Variable" && isSecretVar(c.Target) {
			if c.Mask != "true" || c.Value != "" || c.Default != "" {
				t.Errorf("%s: %s must be masked and empty", file, c.Target)
			}
		}
		byTarget[c.Target] = c
	}
	if tpl.Version != "2" || tpl.Name == "" || tpl.Overview == "" || tpl.Support == "" || tpl.Project == "" || tpl.License != "Apache-2.0" || tpl.Category == "" {
		t.Errorf("%s: version, Name, Overview, Support, Project, Category or License missing", file)
	}
	if tpl.Privileged != "false" {
		t.Errorf("%s: Privileged = %q, want false (decision P3-g)", file, tpl.Privileged)
	}
	if strings.TrimSpace(tpl.PostArgs) != "" {
		t.Errorf("%s: PostArgs %q; the image's own command runs", file, tpl.PostArgs)
	}
	if tpl.TemplateURL != rawBase+"packaging/unraid/"+file {
		t.Errorf("%s: TemplateURL = %q", file, tpl.TemplateURL)
	}
	icon, ok := strings.CutPrefix(tpl.Icon, rawBase)
	if !ok {
		t.Errorf("%s: Icon %q is not a raw URL of this repository", file, tpl.Icon)
	} else if _, err := os.Stat(repoPath(icon)); err != nil {
		t.Errorf("%s: Icon points at a missing file: %v", file, err)
	}
	if c := byTarget["OVP_INSTALL_TYPE"]; c.Value != "docker" || c.Display != "always-hide" {
		t.Errorf("%s: OVP_INSTALL_TYPE = %+v, want hidden docker", file, c)
	}
	return tpl, byTarget
}

// unraidService turns a template into the container dockerMan creates from
// it, as a composeService: Variables become environment variables, Ports
// "host:container" mappings (bridge network only), Paths "host:target:mode"
// volumes, and Extra Parameters may only set the user and the PID namespace.
// An empty value falls back to the Default, as in dockerMan. Unraid restarts
// containers through its own autostart, which stands in for "restart".
func unraidService(tpl unraidTemplate) (composeService, error) {
	s := composeService{
		Image:         tpl.Repository,
		ContainerName: tpl.Name,
		Restart:       "unless-stopped",
		Privileged:    strings.EqualFold(tpl.Privileged, "true"),
		Environment:   map[string]string{},
	}
	switch tpl.Network {
	case "bridge":
	case "host":
		s.NetworkMode = "host"
	default:
		return s, fmt.Errorf("network %q", tpl.Network)
	}
	args := strings.Fields(tpl.ExtraParams)
	for i := 0; i < len(args); i++ {
		flag, val, hasVal := strings.Cut(args[i], "=")
		if !hasVal && i+1 < len(args) {
			i++
			val = args[i]
		}
		switch flag {
		case "--user":
			s.User = val
		case "--pid":
			s.PID = val
		default:
			return s, fmt.Errorf("extra parameter %q is not allowed (only --user and --pid)", args[i])
		}
	}
	for _, c := range tpl.Configs {
		// dockerMan's xmlToCommand, for every Type:
		//   $hostConfig = strlen($config['Value']) ? $config['Value'] : $config['Default'];
		// so an empty Variable becomes NAME='' only if its Default is empty too.
		v := c.Value
		if v == "" {
			v = c.Default
		}
		switch c.Type {
		case "Variable":
			s.Environment[c.Target] = v
		case "Port":
			if s.NetworkMode == "" && v != "" {
				s.Ports = append(s.Ports, v+":"+c.Target)
			}
		case "Path":
			if strings.TrimSpace(v) != "" {
				s.Volumes = append(s.Volumes, v+":"+c.Target+":"+c.Mode)
			}
		}
	}
	return s, nil
}

// unraidChecked converts a template and applies unraidAllowed, ready for
// checkHub or checkAgent.
func unraidChecked(t *testing.T, file string, tpl unraidTemplate) composeService {
	t.Helper()
	s, err := unraidService(tpl)
	if err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	allow, ok := unraidAllowed[file]
	if !ok {
		t.Fatalf("%s: no unraidAllowed entry", file)
	}
	if s.User != allow.user {
		t.Errorf("%s: user %q, want %q (--user in Extra Parameters)", file, s.User, allow.user)
	} else {
		s.User = ""
	}
	seen := map[string]bool{}
	var vols []string
	for _, v := range s.Volumes {
		shared, ok := allow.volumes[v]
		switch {
		case !ok:
			vols = append(vols, v)
		case shared != "":
			vols = append(vols, shared)
		}
		seen[v] = seen[v] || ok
	}
	s.Volumes = vols
	for _, v := range slices.Sorted(maps.Keys(allow.volumes)) {
		if !seen[v] {
			t.Errorf("%s: no volume %q", file, v)
		}
	}
	return s
}

func TestUnraidHubTemplate(t *testing.T) {
	const file = "omniviewplus-hub.xml"
	tpl, c := loadUnraid(t, file)
	checkHub(t, file, unraidChecked(t, file, tpl))
	if !strings.HasPrefix(tpl.Repository, hubImage) || tpl.Network != "bridge" {
		t.Errorf("Repository %q, Network %q", tpl.Repository, tpl.Network)
	}
	if tpl.WebUI != "http://[IP]:[PORT:4399]/" || tpl.ExtraParams != "--user 99:100" {
		t.Errorf("WebUI %q, ExtraParams %q", tpl.WebUI, tpl.ExtraParams)
	}
	if p := c["4399"]; p.Type != "Port" || p.Mode != "tcp" || p.Value != "4399" {
		t.Errorf("port 4399 = %+v", p)
	}
	if d := c["/data"]; d.Type != "Path" || d.Mode != "rw" || d.Default != "/mnt/user/appdata/omniviewplus-hub" {
		t.Errorf("/data = %+v", d)
	}
	if !strings.Contains(c["/data"].Description, "keep the appdata share private") || !strings.Contains(c["/data"].Description, "already exists must belong to 99:100") {
		t.Error("/data: the description must say that an existing folder needs owner 99:100 and that the share should stay private")
	}
	// Same hub settings as deploy/docker-compose.yml (D20, D41).
	for k, want := range map[string]string{"OVP_PUBLIC_URL": "", "OVP_TRUSTED_PROXIES": "", "OVP_UPDATE_CHECK": "true"} {
		if v, ok := c[k]; !ok || v.Type != "Variable" || v.Value != want {
			t.Errorf("%s = %+v, want a Variable with %q", k, v, want)
		}
	}
}

func TestUnraidAgentTemplate(t *testing.T) {
	const file = "omniviewplus-agent.xml"
	tpl, c := loadUnraid(t, file)
	checkAgent(t, file, unraidChecked(t, file, tpl))
	if !strings.HasPrefix(tpl.Repository, agentImage) || tpl.Network != "host" || tpl.WebUI != "" {
		t.Errorf("Repository %q, Network %q, WebUI %q", tpl.Repository, tpl.Network, tpl.WebUI)
	}
	if tpl.ExtraParams != "--pid=host" {
		t.Errorf("ExtraParams %q, want --pid=host only (the image's user 10001, decision P3-y)", tpl.ExtraParams)
	}
	for _, m := range []string{"/proc", "/sys", "/", "/mnt"} {
		var found bool
		for _, cfg := range c {
			if cfg.Type == "Path" && cfg.Value == m {
				found = true
				if cfg.Display != "always-hide" || cfg.Required != "true" {
					t.Errorf("host %s: %+v, want hidden and required", m, cfg)
				}
			}
		}
		if !found {
			t.Errorf("no Path for the host's %s", m)
		}
	}
	if s := c["/var/lib/ovp-agent"]; s.Mode != "rw" || s.Value != "omniviewplus-agent-state" || s.Default != s.Value {
		t.Errorf("state = %+v, want the named volume omniviewplus-agent-state (decision P3-y)", s)
	}
	if c["OVP_HUB"].Required != "true" || c["OVP_ENROLL_TOKEN"].Mask != "true" || c["OVP_TOKEN"].Mask != "true" {
		t.Error("the hub address must be required and both tokens masked")
	}
	// The Docker socket is an opt-in (D1, D4, P3-g): no Path mounts it, and
	// Requires tells how to add it, with the D4 warning.
	for _, cfg := range c {
		if strings.Contains(cfg.Value+cfg.Default+cfg.Target, ".sock") {
			t.Errorf("%s mounts a socket; the Docker socket is an opt-in", cfg.Name)
		}
	}
	for _, want := range []string{optInWarning, "/var/run/docker.sock", "--group-add"} {
		if !strings.Contains(tpl.Requires, want) {
			t.Errorf("Requires lacks %q", want)
		}
	}
	// The root mount has no rslave (see unraidAllowed): the agent pins every
	// file system mounted at its start. The template says what to do.
	if !strings.Contains(c["/host/root"].Description, "stop it before unmounting") {
		t.Errorf("/host/root: the description must say to stop the agent before unmounting")
	}
	if !strings.Contains(c["/host/root/mnt"].Description, "keeps its own mount options") {
		t.Errorf("/host/root/mnt: the description must say that disks mounted later keep their own mount options (probably writable)")
	}
	for _, want := range []string{"Stop the agent container before you unmount", "busy", "10001", "99:100", "probably writable inside the container"} {
		if !strings.Contains(tpl.Requires, want) {
			t.Errorf("Requires lacks %q", want)
		}
	}
}

// TestUnraidConversionRejects checks that unraidService and the shared checks
// catch what a template must not do.
func TestUnraidConversionRejects(t *testing.T) {
	tpl, _ := loadUnraid(t, "omniviewplus-agent.xml")
	for _, extra := range []string{"--pid=host --user 99:100 --cap-add SYS_ADMIN", "--privileged", "--pid=host -v /:/x"} {
		bad := tpl
		bad.ExtraParams = extra
		if _, err := unraidService(bad); err == nil {
			t.Errorf("ExtraParams %q was accepted", extra)
		}
	}
	bad := tpl
	bad.Privileged = "true"
	s, err := unraidService(bad)
	if err != nil || !s.Privileged {
		t.Fatalf("Privileged true: %v, %+v", err, s)
	}
	s.User = ""
	if errs := record(t, func(tb testing.TB) { checkUnprivileged(tb, "bad", s) }); len(errs) == 0 {
		t.Error("checkUnprivileged accepted a privileged template")
	}
}

func TestUnraidProfile(t *testing.T) {
	var p struct {
		XMLName xml.Name `xml:"CommunityApplications"`
		Profile string   `xml:"Profile"`
		Icon    string   `xml:"Icon"`
		WebPage string   `xml:"WebPage"`
	}
	if err := xml.Unmarshal(readRepoFile(t, "packaging/unraid/ca_profile.xml"), &p); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(p.Profile) == "" || !strings.HasPrefix(p.Icon, rawBase) || p.WebPage == "" {
		t.Errorf("ca_profile.xml: Profile, Icon and WebPage are needed: %+v", p)
	}
}
