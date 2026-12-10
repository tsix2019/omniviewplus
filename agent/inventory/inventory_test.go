package inventory

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func put(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLinuxDisks(t *testing.T) {
	sys := t.TempDir()
	put(t, sys, "block/sda/size", "2000\n")
	put(t, sys, "block/sda/queue/rotational", "1\n")
	put(t, sys, "block/sda/device/model", "WDC WD10  \n")
	put(t, sys, "block/sda/sda1/partition", "1\n")
	put(t, sys, "block/sda/sda1/size", "1500\n")
	put(t, sys, "block/sda/queue/scheduler", "none\n") // not a partition
	put(t, sys, "block/nvme0n1/size", "4000\n")
	put(t, sys, "block/nvme0n1/queue/rotational", "0\n")
	put(t, sys, "block/loop0/size", "8\n")
	put(t, sys, "block/zram0/size", "8\n")

	got := linuxDisks(sys, map[string]mount{
		"sda1":    {point: "/", fstype: "ext4"},
		"nvme0n1": {point: "/data", fstype: "xfs"},
	})
	want := []hwDisk{
		{Name: "nvme0n1", Size: 4000 * 512, Partitions: []hwPart{{Name: "nvme0n1", Mount: "/data", FSType: "xfs", Size: 4000 * 512}}},
		{Name: "sda", Model: "WDC WD10", Size: 2000 * 512, Rotational: true, Partitions: []hwPart{{Name: "sda1", Mount: "/", FSType: "ext4", Size: 1500 * 512}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("linuxDisks =\n %+v\nwant\n %+v", got, want)
	}
}

func TestNICsAndBoard(t *testing.T) {
	sys := t.TempDir()
	put(t, sys, "class/net/eth0/speed", "2500\n")
	put(t, sys, "class/net/wlan0/speed", "-1\n")
	put(t, sys, "class/dmi/id/board_vendor", "ACME\n")
	put(t, sys, "class/dmi/id/board_name", "X1\n")
	put(t, sys, "class/dmi/id/bios_version", "1.2.3\n")
	put(t, sys, "class/dmi/id/board_serial", "SECRET-SERIAL\n")

	got := nics(sys, []iface{
		{Name: "lo", Loopback: true, Addrs: []string{"127.0.0.1/8"}},
		{Name: "docker0", MAC: "02:42:00:00:00:01", Addrs: []string{"172.17.0.1/16"}},
		{Name: "eth0", MAC: "aa:bb:cc:dd:ee:ff", MTU: 1500, Addrs: []string{"192.168.1.10/24"}},
		{Name: "wlan0", MAC: "aa:bb:cc:dd:ee:00", MTU: 1500},
	})
	want := []hwNIC{
		{Name: "eth0", MAC: "aa:bb:cc:dd:ee:ff", MTU: 1500, SpeedMbps: 2500, Addrs: []string{"192.168.1.10/24"}},
		{Name: "wlan0", MAC: "aa:bb:cc:dd:ee:00", MTU: 1500, Addrs: []string{}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("nics =\n %+v\nwant\n %+v", got, want)
	}

	b := board(sys, filepath.Join(sys, "missing"))
	if (b != hwBoard{Vendor: "ACME", Product: "X1", BIOSVersion: "1.2.3"}) {
		t.Errorf("board = %+v", b)
	}

	// Boards without DMI (routers): fall back to the device-tree model.
	dt := filepath.Join(t.TempDir(), "model")
	os.WriteFile(dt, []byte("GL.iNet GL-MT6000\x00"), 0o644)
	if b := board(t.TempDir(), dt); b.Product != "GL.iNet GL-MT6000" {
		t.Errorf("device-tree product = %q", b.Product)
	}
}

func TestFitTruncatesOversizedDocument(t *testing.T) {
	d := &hwDoc{Disks: []hwDisk{}, NICs: []hwNIC{}}
	for i := 0; i < 3000; i++ {
		d.NICs = append(d.NICs, hwNIC{Name: fmt.Sprintf("eth%d", i), MAC: "aa:bb:cc:dd:ee:ff", Addrs: []string{"192.168.1.10/24"}})
	}
	b, err := fit(d)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) > MaxHardwareBytes {
		t.Errorf("document is %d bytes, limit %d", len(b), MaxHardwareBytes)
	}
	if len(d.NICs) == 0 || len(d.NICs) == 3000 {
		t.Errorf("expected a truncated, non-empty NIC list, got %d", len(d.NICs))
	}
}

func TestHardwareSmoke(t *testing.T) {
	b, err := Hardware(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(b) > MaxHardwareBytes {
		t.Fatalf("hardware JSON is %d bytes", len(b))
	}
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"host", "cpu", "memory", "disks", "nics", "board"} {
		if _, ok := doc[key]; !ok {
			t.Errorf("missing top-level key %q", key)
		}
	}
	if doc["host"].(map[string]any)["os"] != runtime.GOOS {
		t.Errorf("host.os = %v", doc["host"])
	}
	lower := strings.ToLower(string(b))
	if strings.Contains(lower, `serial":`) || strings.Contains(lower, `uuid":`) {
		t.Error("the hardware document must not contain serial-number or UUID fields")
	}
}

func TestPrivateIPs(t *testing.T) {
	got := privateIPs([]iface{
		{Name: "lo", Loopback: true, Addrs: []string{"127.0.0.1/8"}},
		{Name: "docker0", Addrs: []string{"172.17.0.1/16"}},
		{Name: "eth0", Addrs: []string{"192.168.1.10/24", "fe80::1/64", "fd00::10/64", "203.0.113.5/24"}},
		{Name: "wg0", Addrs: []string{"10.8.0.2/24", "not-an-address"}},
	})
	want := []string{"10.8.0.2", "192.168.1.10", "fd00::10"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("privateIPs = %v, want %v", got, want)
	}
}

func TestNetInfoPublicIP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ip":
			fmt.Fprint(w, " 203.0.113.5\n")
		case "/junk":
			fmt.Fprint(w, "<html>hello</html>")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	decode := func(b []byte) (doc netInfoDoc) {
		if err := json.Unmarshal(b, &doc); err != nil {
			t.Fatal(err)
		}
		return doc
	}

	b, err := NetInfo(context.Background(), srv.URL+"/ip", srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	if doc := decode(b); doc.PublicIP != "203.0.113.5" || doc.PublicIPSource != srv.URL+"/ip" {
		t.Errorf("doc = %+v", doc)
	}
	if !strings.Contains(string(b), `"private_ips":[`) {
		t.Errorf("private_ips must always be an array: %s", b)
	}

	for _, u := range []string{srv.URL + "/junk", srv.URL + "/404", ""} {
		b, err := NetInfo(context.Background(), u, srv.Client())
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "public_ip") {
			t.Errorf("url %q: public_ip must be omitted: %s", u, b)
		}
	}
}

func TestPlatform(t *testing.T) {
	platform, _ := Platform(context.Background())
	if platform != strings.TrimSpace(platform) {
		t.Errorf("platform %q has stray whitespace", platform)
	}
}
