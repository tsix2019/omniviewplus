//go:build linux && !ovp_no_router

package collector

import (
	"net/netip"
	"reflect"
	"testing"
)

// The router fixtures are built from the structures in netifd, rpcd and the
// mwan3 rpcd plugin. They hold only documentation addresses (192.0.2.0/24,
// 198.51.100.0/24, 203.0.113.0/24, 2001:db8::/32) and locally administered
// MACs. fixture (deep_test.go) reads them from testdata/router.

func TestParseInterfaceDump(t *testing.T) {
	ifaces, err := parseInterfaceDump([]byte(fixture(t, "router/interface_dump.json")))
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]ubusInterface{}
	var names []string
	for _, i := range ifaces {
		byName[i.Name] = i
		names = append(names, i.Name)
	}
	if !reflect.DeepEqual(names, []string{"lan", "loopback", "wan", "wan6", "wanb"}) {
		t.Fatalf("names = %v", names)
	}
	wan, wan6, wanb, lan := byName["wan"], byName["wan6"], byName["wanb"], byName["lan"]
	if !wan.hasDefaultRoute() || !wan6.hasDefaultRoute() || lan.hasDefaultRoute() || wanb.hasDefaultRoute() {
		t.Error("default route detection is wrong")
	}
	if dev, ok := wan.pingDevice(); !ok || dev != "eth1" {
		t.Errorf("wan pingDevice = %q %v", dev, ok)
	}
	if dev, ok := wanb.pingDevice(); !ok || dev != "eth2" || wanb.Up {
		t.Errorf("wanb: device %q %v, up %v (a down interface has no l3_device)", dev, ok, wanb.Up)
	}
	v4, v6 := netip.MustParseAddr("192.0.2.53"), netip.MustParseAddr("2001:db8::53")
	if !wan.hasFamily(v4) || wan.hasFamily(v6) || wan6.hasFamily(v4) || !wan6.hasFamily(v6) {
		t.Error("address family detection is wrong")
	}
	if !wan.hasFamily(netip.MustParseAddr("::ffff:192.0.2.53")) {
		t.Error("an IPv4-mapped target is IPv4")
	}
	if _, err := parseInterfaceDump([]byte(`{"interface": [`)); err == nil {
		t.Error("truncated JSON must fail")
	}
}

func TestParseInterfaceDumpWan6Down(t *testing.T) {
	ifaces, err := parseInterfaceDump([]byte(fixture(t, "router/interface_dump_wan6_down.json")))
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range ifaces {
		if i.Name != "wan6" {
			continue
		}
		if i.Up || i.hasDefaultRoute() || i.L3Device != "" {
			t.Fatalf("wan6 = %+v, want down without routes or l3_device", i)
		}
		if dev, ok := i.pingDevice(); !ok || dev != "eth1" {
			t.Fatalf("wan6 pingDevice = %q %v", dev, ok)
		}
		return
	}
	t.Fatal("wan6 missing")
}

func TestPingDeviceRejectsOddNames(t *testing.T) {
	for _, dev := range []string{"@wan", "a;b", "eth 1", "", "abcdefghijklmnop", "-eth1"} {
		if _, ok := (ubusInterface{L3Device: dev}).pingDevice(); ok {
			t.Errorf("pingDevice accepted %q", dev)
		}
	}
	for _, dev := range []string{"eth1", "pppoe-wan", "br-lan.10", "wg0", "phy1-ap0"} {
		if !ifnameOK(dev) {
			t.Errorf("ifnameOK rejected %q", dev)
		}
	}
}

func TestParseWirelessStatus(t *testing.T) {
	aps, err := parseWirelessStatus([]byte(fixture(t, "router/wireless_status.json")))
	if err != nil {
		t.Fatal(err)
	}
	want := []wifiAP{
		{Radio: "radio0", SSID: "OpenWrt", Ifname: "phy0-ap0"},
		{Radio: "radio1", SSID: "OpenWrt_5G", Ifname: "phy1-ap0"},
		{Radio: "radio1", SSID: "Guest", Ifname: "phy1-ap1"},
	}
	if !reflect.DeepEqual(aps, want) {
		t.Fatalf("aps = %+v\nwant %+v", aps, want)
	}
}

func TestParseAssocCount(t *testing.T) {
	cases := map[string]int{"assoclist_phy0-ap0.json": 2, "assoclist_phy1-ap0.json": 1, "assoclist_phy1-ap1.json": 0}
	for name, want := range cases {
		n, err := parseAssocCount([]byte(fixture(t, "router/"+name)))
		if err != nil || n != want {
			t.Errorf("%s: %d, %v; want %d", name, n, err, want)
		}
	}
	if _, err := parseAssocCount([]byte("Command failed: Not found")); err == nil {
		t.Error("non-JSON output must fail")
	}
}

func TestParseMwan3Status(t *testing.T) {
	got, err := parseMwan3Status([]byte(fixture(t, "router/mwan3_status.json")))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, map[string]bool{"wan": true, "wanb": false}) {
		t.Fatalf("status = %v", got)
	}
	got, err = parseMwan3Status([]byte(fixture(t, "router/mwan3_status_nan.json")))
	if err != nil {
		t.Fatalf("nan must be tolerated: %v", err)
	}
	if !reflect.DeepEqual(got, map[string]bool{"wan": true, "wanb": false}) {
		t.Fatalf("status with nan = %v", got)
	}
	if _, err := parseMwan3Status([]byte("Command failed: Not found")); err == nil {
		t.Error("non-JSON output must fail")
	}
	// mwan3 does not track an interface without track_ip: that is not
	// "offline".
	got, err = parseMwan3Status([]byte(`{"interfaces": {"wan": {"status": "online", "enabled": true},
		"lte": {"status": "notracking", "enabled": true, "up": true, "track_ip": []}}}`))
	if err != nil || !reflect.DeepEqual(got, map[string]bool{"wan": true}) {
		t.Fatalf("status with notracking = %v, %v", got, err)
	}
}

func TestParseInterfaceDumpAutostart(t *testing.T) {
	ifaces, err := parseInterfaceDump([]byte(fixture(t, "router/interface_dump.json")))
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range ifaces {
		if i.takenDown() {
			t.Errorf("%s: taken down, but the fixture has autostart true", i.Name)
		}
	}
	ifaces, err = parseInterfaceDump([]byte(`{"interface": [
		{"interface": "a", "up": false, "autostart": false},
		{"interface": "b", "up": false},
		{"interface": "c", "up": true, "autostart": false}]}`))
	if err != nil || len(ifaces) != 3 {
		t.Fatalf("ifaces = %+v, %v", ifaces, err)
	}
	if !ifaces[0].takenDown() || ifaces[1].takenDown() || ifaces[2].takenDown() {
		t.Errorf("takenDown = %v %v %v; want true only for a down interface with autostart false",
			ifaces[0].takenDown(), ifaces[1].takenDown(), ifaces[2].takenDown())
	}
}

func TestParseUbusListAndLeases(t *testing.T) {
	objs := parseUbusList([]byte(fixture(t, "router/ubus_list.txt")))
	for _, o := range []string{"mwan3", "iwinfo", "network.wireless", "network.interface"} {
		if !objs[o] {
			t.Errorf("object %q missing", o)
		}
	}
	if parseUbusList([]byte(fixture(t, "router/ubus_list_minimal.txt")))["iwinfo"] {
		t.Error("minimal list has no iwinfo")
	}
	if n := countLeases([]byte(fixture(t, "router/dhcp.leases"))); n != 3 {
		t.Errorf("countLeases = %d, want 3", n)
	}
	if n := countLeases(nil); n != 0 {
		t.Errorf("countLeases(nil) = %d", n)
	}
}
