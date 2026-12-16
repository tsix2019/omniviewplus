package capability

import (
	"regexp"
	"testing"
)

func TestAllMatchSpec(t *testing.T) {
	want := []string{
		"probe.icmp", "probe.dns", "probe.tls", "probe.container", "probe.multistep", "probe.http_json",
		"snapshot.containers", "snapshot.smart", "snapshot.pools", "snapshot.services", "logs.container",
	}
	got := []string{
		ProbeICMP, ProbeDNS, ProbeTLS, ProbeContainer, ProbeMultistep, ProbeHTTPJSON,
		SnapshotContainers, SnapshotSmart, SnapshotPools, SnapshotServices, LogsContainer,
	}
	re := regexp.MustCompile(`^[a-z][a-z0-9_.]{0,63}$`)
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("constant %d = %q, want %q", i, got[i], want[i])
		}
		if !re.MatchString(got[i]) {
			t.Errorf("%q does not match the capability pattern", got[i])
		}
	}
}

func TestForSnapshotAndHas(t *testing.T) {
	for _, k := range Kinds {
		c := ForSnapshot(k)
		if !Has([]string{SnapshotContainers, SnapshotSmart, SnapshotPools, SnapshotServices, SnapshotClients}, c) {
			t.Errorf("ForSnapshot(%q) = %q is not a known capability", k, c)
		}
	}
	if Has(nil, LogsContainer) {
		t.Error("Has(nil, …) must be false")
	}
	if !Has([]string{"x", LogsContainer}, LogsContainer) {
		t.Error("Has must find an existing capability")
	}
}

func TestUpgradeSignedCapability(t *testing.T) {
	if UpgradeSigned != "upgrade.signed" {
		t.Errorf("UpgradeSigned = %q, want upgrade.signed", UpgradeSigned)
	}
	if !regexp.MustCompile(`^[a-z][a-z0-9_.]{0,63}$`).MatchString(UpgradeSigned) {
		t.Errorf("%q does not match the capability pattern", UpgradeSigned)
	}
}
