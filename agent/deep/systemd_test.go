package deep

import (
	"reflect"
	"strings"
	"testing"
)

func TestSystemdLines(t *testing.T) {
	all := allGroups
	none := func(string) bool { return false }
	onlyDisk := func(g string) bool { return g == "disk" }
	both := Privileges{Docker: true, Smart: true}

	// Default (D1): phase 1's hardening, no groups, no capabilities.
	if got := SystemdLines(Privileges{}, all); !reflect.DeepEqual(got, []string{
		"CapabilityBoundingSet=", "AmbientCapabilities=",
	}) {
		t.Errorf("default: %v", got)
	}
	if got := SystemdLines(both, all); !reflect.DeepEqual(got, []string{
		"CapabilityBoundingSet=CAP_SYS_RAWIO CAP_SYS_ADMIN", "AmbientCapabilities=CAP_SYS_RAWIO CAP_SYS_ADMIN",
		"SupplementaryGroups=docker disk",
	}) {
		t.Errorf("both, all groups: %v", got)
	}
	if got := SystemdLines(both, none); !reflect.DeepEqual(got, []string{
		"CapabilityBoundingSet=CAP_SYS_RAWIO CAP_SYS_ADMIN", "AmbientCapabilities=CAP_SYS_RAWIO CAP_SYS_ADMIN",
	}) {
		t.Errorf("both, no groups: %v", got)
	}
	if got := SystemdLines(both, onlyDisk); !reflect.DeepEqual(got, []string{
		"CapabilityBoundingSet=CAP_SYS_RAWIO CAP_SYS_ADMIN", "AmbientCapabilities=CAP_SYS_RAWIO CAP_SYS_ADMIN",
		"SupplementaryGroups=disk",
	}) {
		t.Errorf("both, only disk: %v", got)
	}
	if got := SystemdLines(Privileges{Docker: true}, all); !reflect.DeepEqual(got, []string{
		"CapabilityBoundingSet=", "AmbientCapabilities=", "SupplementaryGroups=docker",
	}) {
		t.Errorf("docker only: %v", got)
	}
	if got := SystemdLines(Privileges{Smart: true}, all); !reflect.DeepEqual(got, []string{
		"CapabilityBoundingSet=CAP_SYS_RAWIO CAP_SYS_ADMIN", "AmbientCapabilities=CAP_SYS_RAWIO CAP_SYS_ADMIN",
		"SupplementaryGroups=disk",
	}) {
		t.Errorf("smart only: %v", got)
	}
	// --enable-journal (P5-a): the systemd-journal group, no capabilities.
	if got := SystemdLines(Privileges{Journal: true}, all); !reflect.DeepEqual(got, []string{
		"CapabilityBoundingSet=", "AmbientCapabilities=", "SupplementaryGroups=systemd-journal",
	}) {
		t.Errorf("journal only: %v", got)
	}
	if got := SystemdLines(Privileges{Journal: true}, none); !reflect.DeepEqual(got, []string{
		"CapabilityBoundingSet=", "AmbientCapabilities=",
	}) {
		t.Errorf("journal, no group: %v", got)
	}
	if got := SystemdLines(Privileges{Docker: true, Smart: true, Journal: true}, all); !reflect.DeepEqual(got, []string{
		"CapabilityBoundingSet=CAP_SYS_RAWIO CAP_SYS_ADMIN", "AmbientCapabilities=CAP_SYS_RAWIO CAP_SYS_ADMIN",
		"SupplementaryGroups=docker disk systemd-journal",
	}) {
		t.Errorf("all three: %v", got)
	}
	// Without the flag the group is never named, even where it exists.
	for _, p := range []Privileges{{}, both} {
		for _, l := range SystemdLines(p, all) {
			if strings.Contains(l, "systemd-journal") {
				t.Errorf("%+v: %q without --enable-journal", p, l)
			}
		}
	}
}

const unitHead = `[Unit]
Description=OmniViewPlus agent

[Service]
User=ovp-agent
ExecStart=/opt/ovp-agent/ovp-agent run
NoNewPrivileges=yes
ProtectSystem=strict
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX AF_NETLINK
ReadWritePaths=/opt/ovp-agent /var/lib/ovp-agent
`

func allGroups(string) bool { return true }

func unitWith(p Privileges) string {
	return unitHead + strings.Join(SystemdLines(p, allGroups), "\n") + "\n"
}

func TestCheckSystemdUnitAcceptsRenderedUnits(t *testing.T) {
	for _, p := range []Privileges{{}, {Docker: true}, {Smart: true}, {Docker: true, Smart: true}, {Journal: true}, {Docker: true, Smart: true, Journal: true}} {
		if problems := CheckSystemdUnit(unitWith(p), p, allGroups); len(problems) != 0 {
			t.Errorf("%+v: rendered unit reported problems: %v", p, problems)
		}
		// Rendered without the groups (they do not exist), it still matches.
		none := func(string) bool { return false }
		unit := unitHead + strings.Join(SystemdLines(p, none), "\n") + "\n"
		if problems := CheckSystemdUnit(unit, p, none); len(problems) != 0 {
			t.Errorf("%+v without groups: %v", p, problems)
		}
	}
	both := Privileges{Smart: true, Docker: true}
	// No RestrictAddressFamilies at all allows AF_UNIX.
	noRAF := strings.Replace(unitWith(both), "RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX AF_NETLINK\n", "", 1)
	if p := CheckSystemdUnit(noRAF, both, allGroups); len(p) != 0 {
		t.Errorf("no RestrictAddressFamilies: %v", p)
	}
	// A deny-list that leaves AF_UNIX alone is fine.
	denyRAF := strings.Replace(unitWith(both), "AF_INET AF_INET6 AF_UNIX AF_NETLINK", "~AF_PACKET", 1)
	if p := CheckSystemdUnit(denyRAF, both, allGroups); len(p) != 0 {
		t.Errorf("deny-list RestrictAddressFamilies: %v", p)
	}
	// Split over several lines, the sets are merged.
	split := unitHead + "CapabilityBoundingSet=CAP_SYS_RAWIO\nCapabilityBoundingSet=CAP_SYS_ADMIN\n" +
		"AmbientCapabilities=cap_sys_admin\nAmbientCapabilities=CAP_SYS_RAWIO\nSupplementaryGroups=disk\n"
	if p := CheckSystemdUnit(split, Privileges{Smart: true}, allGroups); len(p) != 0 {
		t.Errorf("merged lines: %v", p)
	}
	// A grant that is reset afterwards is no grant (was a false positive).
	reset := unitWith(Privileges{}) + "AmbientCapabilities=CAP_SYS_RAWIO\nAmbientCapabilities=\nSupplementaryGroups=docker\nSupplementaryGroups=\n"
	if p := CheckSystemdUnit(reset, Privileges{}, allGroups); len(p) != 0 {
		t.Errorf("reset grants: %v", p)
	}
	// An explicit device allow-list for block devices makes a closed policy acceptable.
	smart := Privileges{Smart: true}
	allowed := unitWith(smart) + "DevicePolicy=closed\nDeviceAllow=block-sd rw\nDeviceAllow=char-nvme rw\n"
	if p := CheckSystemdUnit(allowed, smart, allGroups); len(p) != 0 {
		t.Errorf("device allow-list: %v", p)
	}
}

func TestCheckSystemdUnitReportsBreakingDirectives(t *testing.T) {
	def, smart, docker := Privileges{}, Privileges{Smart: true}, Privileges{Docker: true}
	defUnit, smartUnit, dockerUnit := unitWith(def), unitWith(smart), unitWith(docker)
	noBounding := func(u string) string {
		return strings.Replace(strings.Replace(u, "CapabilityBoundingSet=CAP_SYS_RAWIO CAP_SYS_ADMIN\n", "", 1), "CapabilityBoundingSet=\n", "", 1)
	}
	cases := []struct {
		name string
		unit string
		p    Privileges
	}{
		{"missing ambient capabilities", strings.Replace(smartUnit, "AmbientCapabilities=CAP_SYS_RAWIO CAP_SYS_ADMIN", "AmbientCapabilities=", 1), smart},
		{"no CAP_SYS_ADMIN for NVMe", strings.Replace(smartUnit, "AmbientCapabilities=CAP_SYS_RAWIO CAP_SYS_ADMIN", "AmbientCapabilities=CAP_SYS_RAWIO", 1), smart},
		{"empty bounding set", strings.Replace(smartUnit, "CapabilityBoundingSet=CAP_SYS_RAWIO CAP_SYS_ADMIN", "CapabilityBoundingSet=", 1), smart},
		{"deny-list bounding set", strings.Replace(smartUnit, "CapabilityBoundingSet=CAP_SYS_RAWIO CAP_SYS_ADMIN", "CapabilityBoundingSet=~CAP_NET_RAW", 1), smart},
		{"private devices", smartUnit + "PrivateDevices=true\n", smart},
		{"closed device policy", smartUnit + "DevicePolicy=closed\n", smart},
		{"private users (smart)", smartUnit + "PrivateUsers=yes\n", smart},
		{"private users (docker)", dockerUnit + "PrivateUsers=yes\n", docker},
		{"no unix sockets", strings.Replace(dockerUnit, " AF_UNIX", "", 1), docker},
		{"unix sockets denied", strings.Replace(dockerUnit, "AF_INET AF_INET6 AF_UNIX AF_NETLINK", "~AF_UNIX", 1), docker},
		// Least privilege: nothing is granted that was not opted in.
		{"capabilities without --enable-smart", defUnit + "AmbientCapabilities=CAP_SYS_RAWIO\n", def},
		{"bounding set without --enable-smart", strings.Replace(defUnit, "CapabilityBoundingSet=", "CapabilityBoundingSet=CAP_SYS_ADMIN", 1), def},
		{"docker group without --enable-docker", defUnit + "SupplementaryGroups=docker\n", def},
		{"disk group without --enable-smart", dockerUnit + "SupplementaryGroups=disk\n", docker},
		{"docker group that does not exist", dockerUnit, docker}, // checked below with groupExists = none
		// The review's probe cases.
		{"no bounding set line (default)", noBounding(defUnit), def},
		{"no bounding set line (smart)", noBounding(smartUnit), smart},
		{"foreign bounding capability", strings.Replace(defUnit, "CapabilityBoundingSet=", "CapabilityBoundingSet=CAP_DAC_OVERRIDE", 1), def},
		{"foreign ambient capability", strings.Replace(defUnit, "AmbientCapabilities=", "AmbientCapabilities=CAP_DAC_OVERRIDE", 1), def},
		{"foreign groups", defUnit + "SupplementaryGroups=root adm\n", def},
		{"grant reset afterwards", smartUnit + "AmbientCapabilities=\n", smart},
		// A bare "~" resets a capability list to the full set (systemd.exec).
		{"bounding set reset to full", defUnit + "CapabilityBoundingSet=~\n", def},
		{"bounding set reset to full (smart)", smartUnit + "CapabilityBoundingSet=~\n", smart},
		{"ambient set reset to full", defUnit + "AmbientCapabilities=~\n", def},
		{"group deny list", defUnit + "SupplementaryGroups=~adm\n", def},
		{"journal group without --enable-journal", defUnit + "SupplementaryGroups=systemd-journal\n", def},
		{"private users (journal)", unitWith(Privileges{Journal: true}) + "PrivateUsers=yes\n", Privileges{Journal: true}},
	}
	for _, c := range cases {
		exists := allGroups
		if c.name == "docker group that does not exist" {
			exists = func(string) bool { return false }
		}
		if p := CheckSystemdUnit(c.unit, c.p, exists); len(p) != 1 {
			t.Errorf("%s: problems = %v, want exactly one", c.name, p)
		}
	}
	// Without opt-ins the other hardening directives are none of our business.
	hardened := defUnit + "PrivateDevices=true\nPrivateUsers=yes\nDevicePolicy=closed\n"
	if p := CheckSystemdUnit(strings.Replace(hardened, " AF_UNIX", "", 1), def, allGroups); len(p) != 0 {
		t.Errorf("default unit: %v", p)
	}
}
