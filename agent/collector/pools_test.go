package collector

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/agent/execx/execxtest"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

func TestParseZpoolList(t *testing.T) {
	ps := parseZpoolList([]byte(fixture(t, "zpool-list.txt")))
	if len(ps) != 2 {
		t.Fatalf("pools = %d", len(ps))
	}
	if p := ps[0]; p.Type != "zfs" || p.Name != "tank" || p.Health != "ok" || p.State != "ONLINE" ||
		p.Total != 7965066559488 || p.Used != 2954937499648 {
		t.Errorf("tank = %+v", p)
	}
	if p := ps[1]; p.Name != "backup" || p.Health != "degraded" || p.State != "DEGRADED" {
		t.Errorf("backup = %+v", p)
	}
}

func TestParseZpoolStatus(t *testing.T) {
	got := parseZpoolStatus([]byte(fixture(t, "zpool-status-backup.txt")))
	want := []poolMember{
		{Name: "mirror-0", State: "DEGRADED"},
		{Name: "sdd", State: "ONLINE"},
		{Name: "9112233445566778899", State: "UNAVAIL"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("members = %+v", got)
	}
	if got := parseZpoolStatus([]byte(fixture(t, "zpool-status-tank.txt"))); len(got) != 4 {
		t.Fatalf("tank members = %+v, want raidz1-0 + 3 disks", got)
	}
}

func TestParseBtrfsUsage(t *testing.T) {
	p, ok := parseBtrfsUsage("/mnt/data", []byte(fixture(t, "btrfs-usage.txt")))
	if !ok {
		t.Fatal("not parsed")
	}
	if p.Type != "btrfs" || p.Name != "/mnt/data" || p.Health != "ok" || p.State != "OK" ||
		p.Total != 8001563222016 || p.Used != 3229403725824 {
		t.Errorf("pool = %+v", p)
	}
	want := []poolMember{{Name: "sdf", State: "ONLINE"}, {Name: "sdg", State: "ONLINE"}}
	if !reflect.DeepEqual(p.Members, want) {
		t.Errorf("members = %+v", p.Members)
	}

	missing := "Overall:\n    Device size:\t100\n    Device missing:\t50\n    Used:\t10\n\nData,RAID1: Size:1, Used:1\n   /dev/sdf\t1\n"
	p, ok = parseBtrfsUsage("/x", []byte(missing))
	if !ok || p.Health != "degraded" || p.State != "MISSING DEVICE" ||
		!reflect.DeepEqual(p.Members, []poolMember{{Name: "sdf", State: "ONLINE"}, {Name: "missing", State: "MISSING"}}) {
		t.Errorf("degraded pool = %+v", p)
	}
	if _, ok := parseBtrfsUsage("/x", []byte("ERROR: not a btrfs filesystem")); ok {
		t.Error("garbage must not parse")
	}
}

func TestBtrfsMounts(t *testing.T) {
	got := btrfsMounts([]byte(fixture(t, "proc/pools/mounts") + "\n/dev/sdz /mnt/my\\040disk btrfs rw 0 0\n/dev/sdy /mnt/a\\011b\\134c btrfs rw 0 0\n"))
	if !reflect.DeepEqual(got, []string{"/mnt/data", "/mnt/my disk", "/mnt/a\tb\\c"}) {
		t.Fatalf("mounts = %q", got)
	}
}

func TestParseMdstat(t *testing.T) {
	ps := parseMdstat([]byte(fixture(t, "proc/pools/mdstat")))
	if len(ps) != 3 {
		t.Fatalf("arrays = %d", len(ps))
	}
	if p := ps[0]; p.Type != "md" || p.Name != "md0" || p.Health != "ok" || p.State != "active" || p.Total != 976630464*1024 ||
		!reflect.DeepEqual(p.Members, []poolMember{{Name: "sdb1", State: "ONLINE"}, {Name: "sda1", State: "ONLINE"}}) {
		t.Errorf("md0 = %+v", p)
	}
	if p := ps[1]; p.Name != "md1" || p.Health != "degraded" || p.Members[0] != (poolMember{Name: "sdj1", State: "FAULTY"}) {
		t.Errorf("md1 = %+v", p)
	}
	if p := ps[2]; p.Name != "md127" || p.Health != "failed" || p.State != "inactive" ||
		p.Members[0] != (poolMember{Name: "sdk1", State: "SPARE"}) {
		t.Errorf("md127 = %+v", p)
	}
}

func poolsFake(t *testing.T) *execxtest.Fake {
	r := execxtest.New()
	r.Set("zpool list -Hp -o name,size,allocated,health", fixture(t, "zpool-list.txt"), 0)
	r.Set("zpool status tank", fixture(t, "zpool-status-tank.txt"), 0)
	r.Set("zpool status backup", fixture(t, "zpool-status-backup.txt"), 0)
	r.Set("btrfs filesystem usage -b /mnt/data", fixture(t, "btrfs-usage.txt"), 0)
	return r
}

func newTestPools(r *execxtest.Fake, proc string) *poolsCollector {
	c := newPools()
	c.preset = &DeepOptions{Runner: r, Clock: testClock(), ProcRoot: filepath.Join("testdata", "proc", proc), Inline: true}
	return c
}

func TestPoolsCollector(t *testing.T) {
	r := poolsFake(t)
	c := newTestPools(r, "pools")
	if u := c.Unsupported(); len(u) != 0 {
		t.Fatalf("Unsupported = %v", u)
	}
	out, err := c.Collect(context.Background(), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	health := map[string]float64{
		"zfs:tank": 0, "zfs:backup": 1, "btrfs:/mnt/data": 0, "md:md0": 0, "md:md1": 1, "md:md127": 2,
	}
	for label, want := range health {
		if got := sampleValue(t, out, metrics.PoolHealth, label); got != want {
			t.Errorf("health %s = %v, want %v", label, got, want)
		}
	}
	if got := sampleValue(t, out, metrics.PoolUsed, "zfs:tank"); got != 2954937499648 {
		t.Errorf("used = %v", got)
	}
	if got := sampleValue(t, out, metrics.PoolTotal, "btrfs:/mnt/data"); got != 8001563222016 {
		t.Errorf("total = %v", got)
	}
	if hasSample(out, metrics.PoolUsed, "md:md0") {
		t.Error("md arrays have no usage")
	}
	if got := sampleValue(t, out, metrics.PoolTotal, "md:md0"); got != 976630464*1024 {
		t.Errorf("md0 total = %v", got)
	}

	var snap poolsSnapshot
	if err := json.Unmarshal(c.Snapshot(), &snap); err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, p := range snap.Pools {
		order = append(order, p.Type+":"+p.Name)
	}
	want := []string{"btrfs:/mnt/data", "md:md0", "md:md1", "md:md127", "zfs:backup", "zfs:tank"}
	if !reflect.DeepEqual(order, want) {
		t.Fatalf("snapshot order = %v", order)
	}
	if len(snap.Pools[5].Members) != 4 {
		t.Errorf("tank members = %+v", snap.Pools[5].Members)
	}

	// A second Collect inside 5 minutes replays the cache.
	c.Collect(context.Background(), time.Second, nil)
	if n := r.Count("zpool list"); n != 1 {
		t.Fatalf("zpool list ran %d times, want 1", n)
	}
}

func TestPoolsCollectorMdOnly(t *testing.T) {
	c := newTestPools(execxtest.New(), "pools")
	if u := c.Unsupported(); !reflect.DeepEqual(u, []string{metrics.PoolUsed}) {
		t.Fatalf("Unsupported = %v, want [pool.used]", u)
	}
	out, _ := c.Collect(context.Background(), 0, nil)
	if len(out) != 6 {
		t.Fatalf("samples = %d, want 6 (health + total for three arrays): %v", len(out), out)
	}
}

func TestPoolsCollectorNothing(t *testing.T) {
	c := newTestPools(execxtest.New(), "none")
	if u := c.Unsupported(); !reflect.DeepEqual(u, poolsMetrics) {
		t.Fatalf("Unsupported = %v, want all", u)
	}
	if c.SnapshotSupported() {
		t.Fatal("snapshot must be unsupported")
	}
	out, _ := c.Collect(context.Background(), 0, nil)
	if len(out) != 0 || c.Snapshot() != nil {
		t.Fatalf("unexpected data: %v", out)
	}
}

func TestReadBtrfsHostRoot(t *testing.T) {
	r := execxtest.New()
	r.Set("btrfs filesystem usage -b /host/root/mnt/data", fixture(t, "btrfs-usage.txt"), 0)
	ps, err := readBtrfs(context.Background(), r, filepath.Join("testdata", "proc", "pools"), "/host/root", nil)
	if err != nil || len(ps) != 1 || ps[0].Name != "/mnt/data" {
		t.Fatalf("pools = %+v, err = %v; the label must stay the host path", ps, err)
	}
}

func TestPoolsCollectorToolFailsQuietly(t *testing.T) {
	// A tool that exits non-zero (no privileges) yields no pools and no error.
	r := execxtest.New()
	r.Set("zpool list -Hp -o name,size,allocated,health", "", 1)
	r.Set("btrfs filesystem usage -b /mnt/data", "", 1)
	c := newTestPools(r, "none")
	out, err := c.Collect(context.Background(), 0, nil)
	if err != nil || len(out) != 0 {
		t.Fatalf("Collect = %v, %v", out, err)
	}
}

func TestFaultedZpoolsKeepHealth(t *testing.T) {
	r := execxtest.New()
	r.Set("zpool list -Hp -o name,size,allocated,health", fixture(t, "zpool-list-faulted.txt"), 0)
	for _, n := range []string{"tank", "lost", "broken"} {
		r.Set("zpool status "+n, "", 1)
	}
	c := newTestPools(r, "none")
	out, _ := c.Collect(context.Background(), 0, nil)
	for label, want := range map[string]float64{"zfs:tank": 0, "zfs:lost": 2, "zfs:broken": 2} {
		if got := sampleValue(t, out, metrics.PoolHealth, label); got != want {
			t.Errorf("health %s = %v, want %v", label, got, want)
		}
	}
	for _, l := range []string{"zfs:lost", "zfs:broken"} {
		if hasSample(out, metrics.PoolUsed, l) || hasSample(out, metrics.PoolTotal, l) {
			t.Errorf("%s: unknown size/allocated must not produce samples", l)
		}
	}
	if len(out) != 5 {
		t.Errorf("samples = %d, want 5 (3 health + used + total for tank): %v", len(out), out)
	}
}

func TestPoolsKeepPreviousOnTransientFailure(t *testing.T) {
	r := poolsFake(t)
	clk := testClock()
	c := newPools()
	c.preset = &DeepOptions{Runner: r, Clock: clk, ProcRoot: filepath.Join("testdata", "proc", "pools"), Inline: true}
	out, _ := c.Collect(context.Background(), 0, nil)
	first := len(out)
	if !hasSample(out, metrics.PoolHealth, "zfs:tank") || !hasSample(out, metrics.PoolHealth, "btrfs:/mnt/data") {
		t.Fatalf("first collect incomplete: %v", out)
	}
	r.Set("zpool list -Hp -o name,size,allocated,health", "", 1)
	r.Set("btrfs filesystem usage -b /mnt/data", "", 1)
	clk.Advance(6 * time.Minute)
	out, _ = c.Collect(context.Background(), 0, nil)
	if len(out) != first || !hasSample(out, metrics.PoolHealth, "zfs:backup") || !hasSample(out, metrics.PoolHealth, "btrfs:/mnt/data") {
		t.Fatalf("previous results were cleared by a transient failure: %d vs %d samples", len(out), first)
	}
	if got := len(c.Snapshot()); got == 0 {
		t.Fatal("snapshot lost")
	}
}

func TestPoolsStaleDataExpires(t *testing.T) {
	r := poolsFake(t)
	clk := testClock()
	c := newPools()
	c.preset = &DeepOptions{Runner: r, Clock: clk, ProcRoot: filepath.Join("testdata", "proc", "pools"), Inline: true}
	c.Collect(context.Background(), 0, nil)
	r.Set("zpool list -Hp -o name,size,allocated,health", "", 1)
	r.Set("btrfs filesystem usage -b /mnt/data", "", 1)

	clk.Advance(poolsInterval + time.Second) // 1 failed interval: still replayed
	out, _ := c.Collect(context.Background(), 0, nil)
	if !hasSample(out, metrics.PoolHealth, "zfs:tank") {
		t.Fatal("data dropped too early")
	}
	for i := 0; i < 3; i++ { // total age now beyond 3 intervals
		clk.Advance(poolsInterval + time.Second)
		out, _ = c.Collect(context.Background(), 0, nil)
	}
	if hasSample(out, metrics.PoolHealth, "zfs:tank") || hasSample(out, metrics.PoolHealth, "btrfs:/mnt/data") {
		t.Fatalf("stale zfs/btrfs data still replayed: %v", out)
	}
	if !hasSample(out, metrics.PoolHealth, "md:md0") {
		t.Fatal("md data must be unaffected")
	}
}
