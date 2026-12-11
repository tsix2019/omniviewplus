package deep

import (
	"reflect"
	"strings"
	"testing"
)

func TestSystemdLines(t *testing.T) {
	all := func(string) bool { return true }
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

func unitWith(p Privileges) string {
	return unitHead + strings.Join(SystemdLines(p, func(string) bool { return true }), "\n") + "\n"
}

func TestCheckSystemdUnitAcceptsRenderedUnits(t *testing.T) {
	for _, p := range []Privileges{{}, {Docker: true}, {Smart: true}, {Docker: true, Smart: true}} {
		if problems := CheckSystemdUnit(unitWith(p), p); len(problems) != 0 {
			t.Errorf("%+v: rendered unit reported problems: %v", p, problems)
		}
	}
	// No CapabilityBoundingSet and no RestrictAddressFamilies at all is fine.
	minimal := "[Service]\nAmbientCapabilities=CAP_SYS_RAWIO CAP_SYS_ADMIN\n"
	if p := CheckSystemdUnit(minimal, Privileges{Smart: true, Docker: true}); len(p) != 0 {
		t.Errorf("minimal unit: %v", p)
	}
	// An explicit device allow-list for block devices makes a closed policy acceptable.
	smart := Privileges{Smart: true}
	allowed := unitWith(smart) + "DevicePolicy=closed\nDeviceAllow=block-sd rw\nDeviceAllow=char-nvme rw\n"
	if p := CheckSystemdUnit(allowed, smart); len(p) != 0 {
		t.Errorf("device allow-list: %v", p)
	}
}

func TestCheckSystemdUnitReportsBreakingDirectives(t *testing.T) {
	smart, docker := Privileges{Smart: true}, Privileges{Docker: true}
	smartUnit, dockerUnit := unitWith(smart), unitWith(docker)
	cases := []struct {
		name string
		unit string
		p    Privileges
	}{
		{"missing ambient capabilities", strings.Replace(smartUnit, "AmbientCapabilities=CAP_SYS_RAWIO CAP_SYS_ADMIN", "AmbientCapabilities=", 1), smart},
		{"no CAP_SYS_ADMIN for NVMe", strings.Replace(smartUnit, "AmbientCapabilities=CAP_SYS_RAWIO CAP_SYS_ADMIN", "AmbientCapabilities=CAP_SYS_RAWIO", 1), smart},
		{"empty bounding set", strings.Replace(smartUnit, "CapabilityBoundingSet=CAP_SYS_RAWIO CAP_SYS_ADMIN", "CapabilityBoundingSet=", 1), smart},
		{"private devices", smartUnit + "PrivateDevices=true\n", smart},
		{"closed device policy", smartUnit + "DevicePolicy=closed\n", smart},
		{"private users (smart)", smartUnit + "PrivateUsers=yes\n", smart},
		{"private users (docker)", dockerUnit + "PrivateUsers=yes\n", docker},
		{"no unix sockets", strings.Replace(dockerUnit, " AF_UNIX", "", 1), docker},
		// Least privilege: nothing is granted that was not opted in.
		{"capabilities without --enable-smart", unitWith(Privileges{}) + "AmbientCapabilities=CAP_SYS_RAWIO\n", Privileges{}},
		{"bounding set without --enable-smart", strings.Replace(unitWith(Privileges{}), "CapabilityBoundingSet=", "CapabilityBoundingSet=CAP_SYS_ADMIN", 1), Privileges{}},
		{"docker group without --enable-docker", unitWith(Privileges{}) + "SupplementaryGroups=docker\n", Privileges{}},
		{"disk group without --enable-smart", dockerUnit + "SupplementaryGroups=disk\n", docker},
	}
	for _, c := range cases {
		if p := CheckSystemdUnit(c.unit, c.p); len(p) != 1 {
			t.Errorf("%s: problems = %v, want exactly one", c.name, p)
		}
	}
	// Without opt-ins the hardening directives are none of our business.
	hardened := unitWith(Privileges{}) + "PrivateDevices=true\nPrivateUsers=yes\nDevicePolicy=closed\n"
	if p := CheckSystemdUnit(strings.Replace(hardened, " AF_UNIX", "", 1), Privileges{}); len(p) != 0 {
		t.Errorf("default unit: %v", p)
	}
}
