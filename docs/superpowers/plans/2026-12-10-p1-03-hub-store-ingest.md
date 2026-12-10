# 服务端存储与接入 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 建立 `ovp-hub` 的地基：配置加载、主密钥、SQLite 存储（完整表结构、单写协程、批量写样本、降采样、保留期、备份）、采集端 WebSocket 接入（两种认证、限流、会话管理），以及一个可运行的最小 `ovp-hub serve` 和负载模拟器。

**Architecture:** `hub/store` 用两个 `*sql.DB`（一个只写连接 + 一个只读连接池）包住 SQLite；所有写操作排队进同一个写协程，样本先进内存缓冲，每 1 秒或满 5000 条提交一次，并维护「序列 → 最新值」的内存缓存。`hub/maintenance` 每分钟调用一次 `Tick`（降采样、保留期、磁盘保护、定时备份），所有步骤幂等。`hub/ingest` 在 `/ws/agent` 上接受采集端连接，认证后把 `Report` 换算成入库时间交给 store，并通过三个回调把事件交给后续计划。`ovp-hub serve` 按规格第 19 节的顺序装配，并留出带标记的扩展点。

**Tech Stack:** Go 1.26、`modernc.org/sqlite`（驱动名 `sqlite`）、`github.com/coder/websocket`、`google.golang.org/protobuf`、`gopkg.in/yaml.v3`、`golang.org/x/sys`、标准库 `log/slog`、`net/http`、`crypto/aes`+`cipher`。

**规格来源：** `docs/superpowers/specs/2026-12-10-phase-1-core-spec.md`（下文称「规格」）。本计划是 8 份计划中的第 3 份，依赖计划 1。

## Global Constraints

- Go 模块：`github.com/tsix2019/omniviewplus`，仓库根目录单一模块，`go 1.26`，不用 `go.work`。
- 编译：`CGO_ENABLED=0`，全部静态；不得引入需要 CGO 的依赖。
- Go 依赖白名单（本计划用到的）：`github.com/coder/websocket`、`modernc.org/sqlite`、`google.golang.org/protobuf`、`gopkg.in/yaml.v3`、`golang.org/x/sys`。不得新增其他依赖。
- 默认端口 4399；环境变量前缀 `OVP_`。
- 代码标识符、注释、提交信息、日志用英文；提交信息用约定式提交（`feat:`、`fix:`、`test:`、`docs:` 等）。
- 每个源文件不加许可证头。
- 时间一律为 Unix 毫秒整数（`int64`）。
- 依赖方向：`hub/*` 只依赖 `proto/*` 和 `internal/*`；`hub/store` 不依赖其他 `hub/*` 包；`hub/*` 不依赖 `agent/*`。
- 所有依赖时间的逻辑通过 `internal/clock` 注入时钟；测试中不使用固定 `sleep`。唯一的例外是网络读写的超时（`context.WithTimeout`），它们是 I/O 截止时间而不是业务逻辑，见文末「规格澄清」第 9 条。
- 规格第 19 节列出的名字和类型不得改动；本计划新增的导出名字都列在文末「本计划新增的导出接口」。
- SQLite：`journal_mode=WAL`、`synchronous=NORMAL`、`busy_timeout=5000`、`foreign_keys=ON`；迁移版本记在 `PRAGMA user_version`。
- 数据库文件名：`<data_dir>/ovp.db`。

**计划 1 已提供（本计划直接使用，签名照抄规格第 19 节）：**

```go
// proto/meta
const ( Name = "OmniViewPlus"; RepoURL = "https://github.com/tsix2019/omniviewplus"; ContactEmail = "tsix2019@gmail.com"; License = "Apache-2.0" )
var ( Version = "dev"; Commit = "none"; Date = "unknown" )

func VersionText(binary string) string   // 规格第 4 节的三行 version 输出

// proto/metrics：指标名常量，如 metrics.CPUUsage = "cpu.usage"（完整列表见规格 19.1）

// proto/ovp/v1/consts.go（手写）
const (
    Subprotocol = "ovp.v1"; ProtocolVersion = 1
    CloseProtocol = 4001; CloseBadToken = 4003; CloseReplaced = 4008; CloseRateLimited = 4029
    PingInterval = 25 * time.Second; PingTimeout = 10 * time.Second
    HeaderEnroll = "X-OVP-Enroll"; HeaderFingerprint = "X-OVP-Fingerprint"
)

// proto/validate
var ErrInvalid = errors.New("validate: invalid")
const ( MaxFrameBytes = 1 << 20; MaxSamples = 4000; MaxProbeResults = 500 )
func CleanString(s string, max int) string
func Hello(h *ovpv1.Hello) error
func Report(r *ovpv1.Report) error
func Hardware(h *ovpv1.Hardware) error
func NetInfo(n *ovpv1.NetInfo) error

// internal/clock
type Clock interface { Now() time.Time; NewTicker(d time.Duration) Ticker; After(d time.Duration) <-chan time.Time }
type Ticker interface { C() <-chan time.Time; Stop() }
func Real() Clock
func NewFake(start time.Time) *Fake
func (f *Fake) Advance(d time.Duration)
func (f *Fake) BlockUntil(n int)   // 阻塞到有 n 个等待者（After/Ticker）为止

// proto/ovp/v1 (package ovpv1)：由 protoc-gen-go 以默认（Open Struct）API 生成。
// 本计划用到的 Go 名字：
//   AgentMessage{Body}，包装类型 AgentMessage_Hello{Hello}、AgentMessage_Report{Report}、
//   AgentMessage_Hardware{Hardware}、AgentMessage_NetInfo{NetInfo}、AgentMessage_UpgradeResult{UpgradeResult}
//   HubMessage{Body}，包装类型 HubMessage_Welcome{Welcome}、HubMessage_Config{Config}、
//   HubMessage_SetRate{SetRate}、HubMessage_RefreshHardware{RefreshHardware}、HubMessage_Upgrade{Upgrade}
//   Hello{Protocol, AgentVersion, InstallType, Hostname, Os, Arch, Platform, Kernel, UnsupportedMetrics, NameHint}
//   Sample{Metric, Label, Value}；ProbeResult{ProbeId, CheckedAtMs, Ok, LatencyMs, Detail}
//   Report{CollectedAtMs, AgeMs, Samples, ProbeResults}；Hardware{Json}；NetInfo{Json}
//   UpgradeResult{Version, Ok, Error}；Welcome{DeviceId, IssuedToken, HubVersion}
//   ProbeSpec{Id, Kind, Target, IntervalSec, TimeoutSec, Expect, ExpectStatus}
//   Config{IntervalSec, Probes}；SetRate{IntervalSec, TtlSec}；RefreshHardware{}；Upgrade{Version, Url, Sha256, Size}
```

本计划对 `clock.Fake` 的假设：可并发调用；`Advance` 不阻塞，到期的 ticker 和 `After` 通道以非阻塞方式投递。如果计划 1 的实现不满足，先修正计划 1 再执行本计划。

**已核实的第三方 API（写代码时照此使用，不要凭记忆改）：**

- `modernc.org/sqlite`：驱动名 `"sqlite"`；DSN 为 `<文件路径>?<查询串>`，每个 `_pragma=name(value)` 在建连时执行一次（`busy_timeout` 总是最先执行），`_txlock=immediate` 让 `BeginTx` 发出 `BEGIN IMMEDIATE`；一次 `Exec` 可以执行多条语句；`VACUUM INTO ?` 接受绑定参数，且不能在事务里执行。
- `github.com/coder/websocket`：`websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{...}})`；`conn.Subprotocol()`；`conn.SetReadLimit(n)`（默认 32768）；`conn.Read(ctx) (MessageType, []byte, error)`；`conn.Write(ctx, websocket.MessageBinary, data)`（可并发调用）；`conn.Ping(ctx)`（必须有另一个协程在 `Read`）；`conn.Close(code, reason)` 做关闭握手（写关闭帧 5 秒超时，再等对端 5 秒），3000–4999 的自定义关闭码可用；`conn.CloseNow()`；`websocket.CloseStatus(err)` 取对端关闭码；客户端 `websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: h, Subprotocols: []string{...}})` 返回 `(*Conn, *http.Response, error)`。
- `google.golang.org/protobuf/proto`：`proto.Marshal(m)`、`proto.Unmarshal(data, m)`。
- `golang.org/x/sys`：`unix.Statfs(path, *unix.Statfs_t)`（`Bavail`、`Bsize` 的整数类型随平台不同，统一转 `uint64`）；`windows.GetDiskFreeSpaceEx(dir *uint16, freeAvail, total, totalFree *uint64) error`。

---

## 文件结构

```
hub/config/
  config.go            Config 类型、Load（参数 > 环境变量 > YAML > 默认值）、校验
  clientip.go          ClientIP：按受信代理解析真实客户端 IP
  config_test.go
hub/secret/
  secret.go            Box：主密钥读取/生成、AES-256-GCM Seal/Unseal
  secret_test.go
hub/store/
  store.go             Store、Open/Close/Write/Reader、写协程
  migrate.go           迁移执行器（embed + PRAGMA user_version）
  migrations/0001_init.sql   规格 8.3 的完整表结构 + 两个清理触发器
  batch.go             样本/探测结果/last_seen 的缓冲与批量提交、序列缓存、Latest* 读取
  devices.go           Device 及其读写、EnrollDevice
  misc.go              settings、device_inventory
  probes.go            Probe、ListProbes、AppendProbeResults、NormalizeProbeTimes
  query.go             QueryRange（范围 → 表映射、点数上限）
  rollup.go            三种降采样 SQL
  retention.go         分批删除过期行
  admin.go             VacuumInto、IntegrityCheck、SchemaVersion
  *_test.go            每个文件一个测试文件；testutil_test.go 放共用辅助函数
hub/maintenance/
  backup.go            Backup、ListBackups、BackupTo
  runner.go            Runner：Tick（磁盘保护、降采样、补算、保留期、定时备份）、Run
  diskfree_unix.go / diskfree_windows.go / diskfree_other.go   DiskFree
  *_test.go
hub/ingest/
  token.go             NewToken、HashToken、格式校验
  limiter.go           每连接限流
  hub.go               Hub、Options、ServeHTTP、认证、会话注册表、对外控制方法
  session.go           单个连接：读循环、心跳、发送
  frames.go            入站帧处理（Report、Hardware、NetInfo、UpgradeResult）
  *_test.go
hub/cmd/ovp-hub/
  main.go              子命令分发、version、usage
  serve.go             app 结构、装配顺序、HTTP 服务、扩展点
  admin.go             backup、doctor
  main_test.go
internal/sim/
  sim.go               Fleet：N 个模拟采集端
  cmd/ovp-sim/main.go  负载测试命令行
  load_test.go         CI 缩小版负载测试（50 台、模拟 1 分钟）
```

任务顺序即依赖顺序：1 config → 2 secret → 3–8 store → 9–10 maintenance → 11–13 ingest → 14 cmd → 15 sim。

---

### Task 1: 配置加载（`hub/config`）

**Files:**
- Create: `hub/config/config.go`
- Create: `hub/config/clientip.go`
- Test: `hub/config/config_test.go`

**Interfaces:**
- Consumes: 无（只用标准库和 `gopkg.in/yaml.v3`）。
- Produces:

```go
package config

type Retention struct{ Raw, M1, H1, Alerts, Audit time.Duration }
type Backup struct { Dir string; Interval time.Duration; Keep int }
type Update struct { Check bool; GitHubMirror string }
type Config struct {
    Listen         string
    DataDir        string          // 绝对路径
    PublicURL      string          // 去掉末尾的 "/"
    TLSCert, TLSKey string
    TrustedProxies []netip.Prefix
    ReportInterval time.Duration
    Retention      Retention
    MinFreeMB      int
    Backup         Backup
    MasterKey      string          // 只来自 OVP_MASTER_KEY
    Update         Update
    LogLevel       string          // debug | info | warn | error
    ConfigFile     string          // 实际尝试读取的配置文件路径
}
// Load 解析 args（不含子命令名），返回配置和剩余的位置参数。
// args 中出现 -h/--help 时返回 flag.ErrHelp。
func Load(args []string, getenv func(string) string) (*Config, []string, error)
func (c *Config) DBPath() string            // <DataDir>/ovp.db
func (c *Config) SlogLevel() slog.Level
func FlagUsage() string                     // 每个参数一行的帮助文本
func ClientIP(r *http.Request, trusted []netip.Prefix) string
```

键与规格 8.2 一一对应；参数名由文件键机械转换（见代码中的表）。`OVP_MASTER_KEY` 没有文件键也没有参数。

- [ ] **Step 1: 写失败的测试**

`hub/config/config_test.go`：

```go
package config

import (
	"errors"
	"flag"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestDefaults(t *testing.T) {
	dir := t.TempDir()
	c, rest, err := Load(nil, env(map[string]string{"OVP_DATA_DIR": dir}))
	if err != nil {
		t.Fatal(err)
	}
	if len(rest) != 0 {
		t.Fatalf("rest = %v", rest)
	}
	if c.Listen != ":4399" || c.DataDir != dir || c.LogLevel != "info" {
		t.Fatalf("unexpected basics: %+v", c)
	}
	if c.ReportInterval != 30*time.Second {
		t.Fatalf("ReportInterval = %v", c.ReportInterval)
	}
	want := Retention{Raw: 24 * time.Hour, M1: 168 * time.Hour, H1: 8760 * time.Hour, Alerts: 2160 * time.Hour, Audit: 4320 * time.Hour}
	if c.Retention != want {
		t.Fatalf("Retention = %+v", c.Retention)
	}
	if c.MinFreeMB != 200 {
		t.Fatalf("MinFreeMB = %d", c.MinFreeMB)
	}
	if c.Backup.Dir != filepath.Join(dir, "backups") || c.Backup.Interval != 24*time.Hour || c.Backup.Keep != 7 {
		t.Fatalf("Backup = %+v", c.Backup)
	}
	if !c.Update.Check || c.Update.GitHubMirror != "" {
		t.Fatalf("Update = %+v", c.Update)
	}
	if c.DBPath() != filepath.Join(dir, "ovp.db") {
		t.Fatalf("DBPath = %s", c.DBPath())
	}
	if c.ConfigFile != filepath.Join(dir, "config.yaml") {
		t.Fatalf("ConfigFile = %s", c.ConfigFile)
	}
}

func TestPrecedenceFlagEnvFile(t *testing.T) {
	dir := t.TempDir()
	yaml := `listen: ":1111"
report_interval: 10s
min_free_mb: 50
retention:
  raw: 48h
backup:
  keep: 3
  interval: 0
update:
  check: false
  github_mirror: https://mirror.example
trusted_proxies:
  - 10.0.0.0/8
  - 192.168.1.1
`
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	c, _, err := Load([]string{"--listen", ":3333"}, env(map[string]string{
		"OVP_DATA_DIR":        dir,
		"OVP_LISTEN":          ":2222",
		"OVP_REPORT_INTERVAL": "20s",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != ":3333" {
		t.Errorf("flag must win: Listen = %s", c.Listen)
	}
	if c.ReportInterval != 20*time.Second {
		t.Errorf("env must beat file: ReportInterval = %v", c.ReportInterval)
	}
	if c.MinFreeMB != 50 || c.Retention.Raw != 48*time.Hour || c.Backup.Keep != 3 || c.Backup.Interval != 0 {
		t.Errorf("file values not applied: %+v", c)
	}
	if c.Update.Check || c.Update.GitHubMirror != "https://mirror.example" {
		t.Errorf("Update = %+v", c.Update)
	}
	want := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("192.168.1.1/32")}
	if len(c.TrustedProxies) != 2 || c.TrustedProxies[0] != want[0] || c.TrustedProxies[1] != want[1] {
		t.Errorf("TrustedProxies = %v", c.TrustedProxies)
	}
}

func TestExplicitConfigMustExist(t *testing.T) {
	dir := t.TempDir()
	_, _, err := Load([]string{"--config", filepath.Join(dir, "missing.yaml")}, env(map[string]string{"OVP_DATA_DIR": dir}))
	if err == nil {
		t.Fatal("want error for missing explicit config file")
	}
}

func TestUnknownFileKeyRejected(t *testing.T) {
	dir := t.TempDir()
	for _, body := range []string{"listn: ':1'\n", "master_key: abc\n"} {
		if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := Load(nil, env(map[string]string{"OVP_DATA_DIR": dir})); err == nil {
			t.Errorf("want error for config %q", body)
		}
	}
}

func TestValidation(t *testing.T) {
	dir := t.TempDir()
	bad := []map[string]string{
		{"OVP_REPORT_INTERVAL": "1s"},
		{"OVP_REPORT_INTERVAL": "301s"},
		{"OVP_RETENTION_RAW": "1h"},
		{"OVP_RETENTION_1M": "24h"},
		{"OVP_RETENTION_1H": "24h"},
		{"OVP_TLS_CERT": "cert.pem"},
		{"OVP_LOG_LEVEL": "loud"},
		{"OVP_BACKUP_KEEP": "0"},
		{"OVP_MIN_FREE_MB": "-1"},
		{"OVP_PUBLIC_URL": "ftp://example.com"},
		{"OVP_TRUSTED_PROXIES": "nope"},
		{"OVP_UPDATE_CHECK": "maybe"},
	}
	for _, m := range bad {
		m["OVP_DATA_DIR"] = dir
		if _, _, err := Load(nil, env(m)); err == nil {
			t.Errorf("want error for %v", m)
		}
	}
}

func TestMasterKeyAndPublicURL(t *testing.T) {
	dir := t.TempDir()
	c, _, err := Load(nil, env(map[string]string{
		"OVP_DATA_DIR": dir, "OVP_MASTER_KEY": "abc", "OVP_PUBLIC_URL": "https://mon.example.com/",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c.MasterKey != "abc" || c.PublicURL != "https://mon.example.com" {
		t.Fatalf("got %+v", c)
	}
}

func TestPositionalArgsAndHelp(t *testing.T) {
	dir := t.TempDir()
	_, rest, err := Load([]string{"--data-dir", dir, "out.db"}, env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if len(rest) != 1 || rest[0] != "out.db" {
		t.Fatalf("rest = %v", rest)
	}
	if _, _, err := Load([]string{"-h"}, env(nil)); !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("err = %v, want flag.ErrHelp", err)
	}
	if FlagUsage() == "" {
		t.Fatal("FlagUsage is empty")
	}
}

func TestDockerDefaultDataDir(t *testing.T) {
	c, _, err := Load(nil, env(map[string]string{"OVP_INSTALL_TYPE": "docker"}))
	if err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.Abs("/data")
	if c.DataDir != want {
		t.Fatalf("DataDir = %s, want %s", c.DataDir, want)
	}
}

func TestClientIP(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	cases := []struct {
		remote, xff, want string
		trusted           []netip.Prefix
	}{
		{"203.0.113.5:1234", "1.2.3.4", "203.0.113.5", trusted},           // peer is not a trusted proxy
		{"10.0.0.2:1234", "1.2.3.4", "1.2.3.4", trusted},                  // single hop
		{"10.0.0.2:1234", "6.6.6.6, 1.2.3.4, 10.0.0.9", "1.2.3.4", trusted}, // rightmost untrusted wins
		{"10.0.0.2:1234", "", "10.0.0.2", trusted},                        // no header
		{"10.0.0.2:1234", "1.2.3.4", "10.0.0.2", nil},                     // nothing trusted
		{"10.0.0.2:1234", "garbage", "10.0.0.2", trusted},                 // unparsable header
	}
	for _, c := range cases {
		r, _ := http.NewRequest("GET", "http://hub/", nil)
		r.RemoteAddr = c.remote
		if c.xff != "" {
			r.Header.Set("X-Forwarded-For", c.xff)
		}
		if got := ClientIP(r, c.trusted); got != c.want {
			t.Errorf("ClientIP(remote=%s, xff=%q) = %s, want %s", c.remote, c.xff, got, c.want)
		}
	}
}
```

- [ ] **Step 2: 运行测试，确认失败**

Run: `go test ./hub/config/`
Expected: 编译失败，输出包含 `undefined: Load`。

- [ ] **Step 3: 实现 `hub/config/config.go`**

```go
// Package config loads the hub configuration from flags, environment
// variables and a YAML file, in that order of precedence.
package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type Retention struct{ Raw, M1, H1, Alerts, Audit time.Duration }

type Backup struct {
	Dir      string
	Interval time.Duration // 0 disables scheduled backups
	Keep     int
}

type Update struct {
	Check        bool
	GitHubMirror string
}

type Config struct {
	Listen         string
	DataDir        string
	PublicURL      string
	TLSCert        string
	TLSKey         string
	TrustedProxies []netip.Prefix
	ReportInterval time.Duration
	Retention      Retention
	MinFreeMB      int
	Backup         Backup
	MasterKey      string
	Update         Update
	LogLevel       string
	ConfigFile     string
}

// key describes one setting and where it can come from.
type key struct {
	file  string // YAML key, dotted for nested maps; "" = not allowed in the file
	env   string
	flag  string // "" = no command-line flag
	usage string
	set   func(c *Config, v string) error
}

func setString(p func(*Config) *string) func(*Config, string) error {
	return func(c *Config, v string) error { *p(c) = v; return nil }
}

func setDuration(p func(*Config) *time.Duration) func(*Config, string) error {
	return func(c *Config, v string) error {
		d, err := time.ParseDuration(v)
		if err != nil {
			return err
		}
		*p(c) = d
		return nil
	}
}

func setInt(p func(*Config) *int) func(*Config, string) error {
	return func(c *Config, v string) error {
		n, err := strconv.Atoi(v)
		if err != nil {
			return err
		}
		*p(c) = n
		return nil
	}
}

func setBool(p func(*Config) *bool) func(*Config, string) error {
	return func(c *Config, v string) error {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return err
		}
		*p(c) = b
		return nil
	}
}

func setProxies(c *Config, v string) error {
	c.TrustedProxies = nil
	for _, part := range strings.Split(v, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if p, err := netip.ParsePrefix(part); err == nil {
			c.TrustedProxies = append(c.TrustedProxies, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(part)
		if err != nil {
			return fmt.Errorf("invalid CIDR or IP %q", part)
		}
		c.TrustedProxies = append(c.TrustedProxies, netip.PrefixFrom(a, a.BitLen()))
	}
	return nil
}

var keys = []key{
	{"listen", "OVP_LISTEN", "listen", "listen address (default :4399)", setString(func(c *Config) *string { return &c.Listen })},
	{"data_dir", "OVP_DATA_DIR", "data-dir", "data directory", setString(func(c *Config) *string { return &c.DataDir })},
	{"public_url", "OVP_PUBLIC_URL", "public-url", "external URL used in install commands and notification links", setString(func(c *Config) *string { return &c.PublicURL })},
	{"tls_cert", "OVP_TLS_CERT", "tls-cert", "TLS certificate file", setString(func(c *Config) *string { return &c.TLSCert })},
	{"tls_key", "OVP_TLS_KEY", "tls-key", "TLS private key file", setString(func(c *Config) *string { return &c.TLSKey })},
	{"trusted_proxies", "OVP_TRUSTED_PROXIES", "trusted-proxies", "comma-separated CIDRs whose X-Forwarded-* headers are trusted", setProxies},
	{"report_interval", "OVP_REPORT_INTERVAL", "report-interval", "base agent report interval, 5s-300s (default 30s)", setDuration(func(c *Config) *time.Duration { return &c.ReportInterval })},
	{"retention.raw", "OVP_RETENTION_RAW", "retention-raw", "retention of raw samples (default 24h)", setDuration(func(c *Config) *time.Duration { return &c.Retention.Raw })},
	{"retention.m1", "OVP_RETENTION_1M", "retention-1m", "retention of 1-minute samples (default 168h)", setDuration(func(c *Config) *time.Duration { return &c.Retention.M1 })},
	{"retention.h1", "OVP_RETENTION_1H", "retention-1h", "retention of 1-hour samples (default 8760h)", setDuration(func(c *Config) *time.Duration { return &c.Retention.H1 })},
	{"retention.alerts", "OVP_RETENTION_ALERTS", "retention-alerts", "retention of resolved alerts (default 2160h)", setDuration(func(c *Config) *time.Duration { return &c.Retention.Alerts })},
	{"retention.audit", "OVP_RETENTION_AUDIT", "retention-audit", "retention of the audit log (default 4320h)", setDuration(func(c *Config) *time.Duration { return &c.Retention.Audit })},
	{"min_free_mb", "OVP_MIN_FREE_MB", "min-free-mb", "pause sample writes below this much free disk space (default 200)", setInt(func(c *Config) *int { return &c.MinFreeMB })},
	{"backup.dir", "OVP_BACKUP_DIR", "backup-dir", "backup directory (default <data_dir>/backups)", setString(func(c *Config) *string { return &c.Backup.Dir })},
	{"backup.interval", "OVP_BACKUP_INTERVAL", "backup-interval", "scheduled backup interval, 0 disables (default 24h)", setDuration(func(c *Config) *time.Duration { return &c.Backup.Interval })},
	{"backup.keep", "OVP_BACKUP_KEEP", "backup-keep", "number of backups to keep (default 7)", setInt(func(c *Config) *int { return &c.Backup.Keep })},
	{"", "OVP_MASTER_KEY", "", "", setString(func(c *Config) *string { return &c.MasterKey })},
	{"update.check", "OVP_UPDATE_CHECK", "update-check", "check GitHub for new releases (default true)", setBool(func(c *Config) *bool { return &c.Update.Check })},
	{"update.github_mirror", "OVP_GITHUB_MIRROR", "github-mirror", "GitHub download mirror prefix", setString(func(c *Config) *string { return &c.Update.GitHubMirror })},
	{"log_level", "OVP_LOG_LEVEL", "log-level", "debug, info, warn or error (default info)", setString(func(c *Config) *string { return &c.LogLevel })},
}

func defaultDataDir(getenv func(string) string) string {
	if getenv("OVP_INSTALL_TYPE") == "docker" {
		return "/data"
	}
	switch runtime.GOOS {
	case "windows":
		pd := getenv("ProgramData")
		if pd == "" {
			pd = `C:\ProgramData`
		}
		return filepath.Join(pd, "OmniViewPlus", "hub")
	case "darwin":
		return "/usr/local/var/ovp-hub"
	default:
		return "/var/lib/ovp-hub"
	}
}

func defaults(getenv func(string) string) *Config {
	return &Config{
		Listen:         ":4399",
		DataDir:        defaultDataDir(getenv),
		ReportInterval: 30 * time.Second,
		Retention: Retention{
			Raw: 24 * time.Hour, M1: 168 * time.Hour, H1: 8760 * time.Hour,
			Alerts: 2160 * time.Hour, Audit: 4320 * time.Hour,
		},
		MinFreeMB: 200,
		Backup:    Backup{Interval: 24 * time.Hour, Keep: 7},
		Update:    Update{Check: true},
		LogLevel:  "info",
	}
}

// Load parses args (without the subcommand name) and returns the effective
// configuration plus the remaining positional arguments.
func Load(args []string, getenv func(string) string) (*Config, []string, error) {
	fl := flag.NewFlagSet("ovp-hub", flag.ContinueOnError)
	fl.SetOutput(io.Discard)
	configPath := fl.String("config", "", "config file (default <data_dir>/config.yaml)")
	flagVals := map[string]*string{}
	for _, k := range keys {
		if k.flag != "" {
			flagVals[k.flag] = fl.String(k.flag, "", k.usage)
		}
	}
	if err := fl.Parse(args); err != nil {
		return nil, nil, err
	}
	flagSet := map[string]bool{}
	fl.Visit(func(f *flag.Flag) { flagSet[f.Name] = true })

	c := defaults(getenv)

	// The data directory decides where the default config file lives, so it
	// is resolved from env and flags before the file is read.
	if v := getenv("OVP_DATA_DIR"); v != "" {
		c.DataDir = v
	}
	if flagSet["data-dir"] {
		c.DataDir = *flagVals["data-dir"]
	}
	explicit := *configPath != ""
	c.ConfigFile = *configPath
	if !explicit {
		c.ConfigFile = filepath.Join(c.DataDir, "config.yaml")
	}
	fileVals, err := readFile(c.ConfigFile, explicit)
	if err != nil {
		return nil, nil, fmt.Errorf("config: %s: %w", c.ConfigFile, err)
	}

	known := map[string]bool{}
	for _, k := range keys {
		if k.file != "" {
			known[k.file] = true
			if v, ok := fileVals[k.file]; ok && v != "" {
				if err := k.set(c, v); err != nil {
					return nil, nil, fmt.Errorf("config: %s: key %s: %w", c.ConfigFile, k.file, err)
				}
			}
		}
		if v := getenv(k.env); v != "" {
			if err := k.set(c, v); err != nil {
				return nil, nil, fmt.Errorf("config: %s: %w", k.env, err)
			}
		}
		if k.flag != "" && flagSet[k.flag] {
			if err := k.set(c, *flagVals[k.flag]); err != nil {
				return nil, nil, fmt.Errorf("config: --%s: %w", k.flag, err)
			}
		}
	}
	var unknown []string
	for name := range fileVals {
		if !known[name] {
			unknown = append(unknown, name)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return nil, nil, fmt.Errorf("config: %s: unknown keys: %s", c.ConfigFile, strings.Join(unknown, ", "))
	}

	if err := c.validate(); err != nil {
		return nil, nil, fmt.Errorf("config: %w", err)
	}
	return c, fl.Args(), nil
}

// readFile returns the YAML file flattened to dotted keys with string values.
func readFile(path string, mustExist bool) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) && !mustExist {
			return nil, nil
		}
		return nil, err
	}
	var raw map[string]any
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	out := map[string]string{}
	flatten("", raw, out)
	return out, nil
}

func flatten(prefix string, m map[string]any, out map[string]string) {
	for k, v := range m {
		name := prefix + k
		switch t := v.(type) {
		case map[string]any:
			flatten(name+".", t, out)
		case []any:
			parts := make([]string, len(t))
			for i, e := range t {
				parts[i] = fmt.Sprint(e)
			}
			out[name] = strings.Join(parts, ",")
		case nil:
			out[name] = ""
		default:
			out[name] = fmt.Sprint(t)
		}
	}
}

func (c *Config) validate() error {
	if c.Listen == "" {
		return errors.New("listen must not be empty")
	}
	if c.DataDir == "" {
		return errors.New("data_dir must not be empty")
	}
	abs, err := filepath.Abs(c.DataDir)
	if err != nil {
		return fmt.Errorf("data_dir: %w", err)
	}
	c.DataDir = abs
	if c.Backup.Dir == "" {
		c.Backup.Dir = filepath.Join(c.DataDir, "backups")
	}
	c.PublicURL = strings.TrimRight(c.PublicURL, "/")
	if c.PublicURL != "" {
		u, err := url.Parse(c.PublicURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("public_url %q must be an http(s) URL", c.PublicURL)
		}
	}
	if (c.TLSCert == "") != (c.TLSKey == "") {
		return errors.New("tls_cert and tls_key must be set together")
	}
	if c.ReportInterval < 5*time.Second || c.ReportInterval > 300*time.Second {
		return fmt.Errorf("report_interval %s out of range 5s-300s", c.ReportInterval)
	}
	// Range queries up to 2h read raw samples and up to 48h read 1-minute
	// samples, so the tiers must be kept at least that long.
	if c.Retention.Raw < 2*time.Hour {
		return errors.New("retention.raw must be at least 2h")
	}
	if c.Retention.M1 < 48*time.Hour {
		return errors.New("retention.m1 must be at least 48h")
	}
	if c.Retention.H1 < c.Retention.M1 {
		return errors.New("retention.h1 must not be shorter than retention.m1")
	}
	if c.Retention.Alerts <= 0 || c.Retention.Audit <= 0 {
		return errors.New("retention.alerts and retention.audit must be positive")
	}
	if c.MinFreeMB < 0 {
		return errors.New("min_free_mb must not be negative")
	}
	if c.Backup.Interval < 0 {
		return errors.New("backup.interval must not be negative")
	}
	if c.Backup.Keep < 1 {
		return errors.New("backup.keep must be at least 1")
	}
	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		return fmt.Errorf("log_level %q must be debug, info, warn or error", c.LogLevel)
	}
	return nil
}

// DBPath is the SQLite database file.
func (c *Config) DBPath() string { return filepath.Join(c.DataDir, "ovp.db") }

func (c *Config) SlogLevel() slog.Level {
	switch c.LogLevel {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// FlagUsage lists every command-line flag with its environment variable.
func FlagUsage() string {
	var b strings.Builder
	fmt.Fprintf(&b, "  --%-18s %s\n", "config", "config file (default <data_dir>/config.yaml)")
	for _, k := range keys {
		if k.flag == "" {
			continue
		}
		fmt.Fprintf(&b, "  --%-18s %s [%s]\n", k.flag, k.usage, k.env)
	}
	return b.String()
}
```

- [ ] **Step 4: 实现 `hub/config/clientip.go`**

```go
package config

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// ClientIP returns the address of the real client. X-Forwarded-For is only
// honoured when the direct peer is inside one of the trusted prefixes; the
// header is then walked right to left and the first untrusted hop wins.
func ClientIP(r *http.Request, trusted []netip.Prefix) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, err := netip.ParseAddr(host)
	if err != nil || !isTrusted(peer, trusted) {
		return host
	}
	last := ""
	parts := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(parts) - 1; i >= 0; i-- {
		a, err := netip.ParseAddr(strings.TrimSpace(parts[i]))
		if err != nil {
			break
		}
		a = a.Unmap()
		last = a.String()
		if !isTrusted(a, trusted) {
			return last
		}
	}
	if last != "" {
		return last
	}
	return host
}

func isTrusted(a netip.Addr, trusted []netip.Prefix) bool {
	a = a.Unmap()
	for _, p := range trusted {
		if p.Contains(a) {
			return true
		}
	}
	return false
}
```

- [ ] **Step 5: 整理依赖并运行测试**

Run: `go mod tidy && go test ./hub/config/`
Expected: `ok  	github.com/tsix2019/omniviewplus/hub/config`

- [ ] **Step 6: 提交**

```bash
git add hub/config go.mod go.sum
git commit -m "feat(hub): load configuration from flags, env and YAML"
```

---

### Task 2: 主密钥与加解密（`hub/secret`）

**Files:**
- Create: `hub/secret/secret.go`
- Test: `hub/secret/secret_test.go`

**Interfaces:**
- Consumes: 无。
- Produces（规格 8.7，签名不得改动）：

```go
package secret

type Box struct{ /* AES-256-GCM */ }
func Open(dataDir string, envKey string) (*Box, error)   // envKey 是 OVP_MASTER_KEY 的值，可为空
func (b *Box) Seal(plaintext []byte) ([]byte, error)      // 输出 nonce||密文
func (b *Box) Unseal(sealed []byte) ([]byte, error)
```

主密钥文件 `<dataDir>/master.key`：内容是 32 字节密钥的标准 Base64 加一个换行（与 `OVP_MASTER_KEY` 同格式，方便迁移到环境变量），权限 0600，首次调用时生成。

- [ ] **Step 1: 写失败的测试**

`hub/secret/secret_test.go`：

```go
package secret

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestSealUnsealRoundTrip(t *testing.T) {
	b, err := Open(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	msg := []byte(`{"webhook":"https://example.com/hook?key=s3cret"}`)
	sealed, err := b.Seal(msg)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte("s3cret")) {
		t.Fatal("sealed output contains plaintext")
	}
	again, _ := b.Seal(msg)
	if bytes.Equal(sealed, again) {
		t.Fatal("two seals of the same plaintext must differ (random nonce)")
	}
	got, err := b.Unseal(sealed)
	if err != nil || !bytes.Equal(got, msg) {
		t.Fatalf("Unseal = %q, %v", got, err)
	}
}

func TestKeyFileIsCreatedOnceAndReused(t *testing.T) {
	dir := t.TempDir()
	b1, err := Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "master.key")
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("master.key mode = %v, want 0600", fi.Mode().Perm())
	}
	sealed, _ := b1.Seal([]byte("hello"))
	b2, err := Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := b2.Unseal(sealed); err != nil || string(got) != "hello" {
		t.Fatalf("second Open must reuse the key: %q, %v", got, err)
	}
}

func TestEnvKeyWinsAndWritesNoFile(t *testing.T) {
	dir := t.TempDir()
	key := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	b, err := Open(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "master.key")); !os.IsNotExist(err) {
		t.Fatal("master.key must not be created when the env key is set")
	}
	sealed, _ := b.Seal([]byte("x"))
	other, _ := Open(t.TempDir(), "")
	if _, err := other.Unseal(sealed); err == nil {
		t.Fatal("a different key must not unseal")
	}
}

func TestRejectsBadInput(t *testing.T) {
	if _, err := Open(t.TempDir(), "not-base64!"); err == nil {
		t.Error("want error for malformed env key")
	}
	short := base64.StdEncoding.EncodeToString([]byte("too short"))
	if _, err := Open(t.TempDir(), short); err == nil {
		t.Error("want error for a key that is not 32 bytes")
	}
	b, _ := Open(t.TempDir(), "")
	if _, err := b.Unseal([]byte{1, 2, 3}); err == nil {
		t.Error("want error for truncated input")
	}
	sealed, _ := b.Seal([]byte("payload"))
	sealed[len(sealed)-1] ^= 0xff
	if _, err := b.Unseal(sealed); err == nil {
		t.Error("want error for tampered ciphertext")
	}
}
```

- [ ] **Step 2: 运行测试，确认失败**

Run: `go test ./hub/secret/`
Expected: 编译失败，输出包含 `undefined: Open`。

- [ ] **Step 3: 实现 `hub/secret/secret.go`**

```go
// Package secret encrypts values at rest with the hub master key.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	keyFile = "master.key"
	keySize = 32
)

// Box seals and unseals small secrets with AES-256-GCM.
type Box struct{ aead cipher.AEAD }

// Open returns a Box keyed by envKey (the value of OVP_MASTER_KEY) or, when
// envKey is empty, by <dataDir>/master.key, which is generated on first use.
func Open(dataDir string, envKey string) (*Box, error) {
	var key []byte
	if envKey != "" {
		k, err := decodeKey(envKey)
		if err != nil {
			return nil, fmt.Errorf("secret: OVP_MASTER_KEY: %w", err)
		}
		key = k
	} else {
		k, err := loadOrCreate(filepath.Join(dataDir, keyFile))
		if err != nil {
			return nil, err
		}
		key = k
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("secret: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("secret: %w", err)
	}
	return &Box{aead: aead}, nil
}

func decodeKey(s string) ([]byte, error) {
	k, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil {
		return nil, errors.New("not valid base64")
	}
	if len(k) != keySize {
		return nil, fmt.Errorf("key must be %d bytes, got %d", keySize, len(k))
	}
	return k, nil
}

func loadOrCreate(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err == nil {
		k, err := decodeKey(string(data))
		if err != nil {
			return nil, fmt.Errorf("secret: %s: %w", path, err)
		}
		return k, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("secret: %w", err)
	}
	key := make([]byte, keySize)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("secret: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("secret: %w", err)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, fmt.Errorf("secret: %w", err)
	}
	_, werr := f.WriteString(base64.StdEncoding.EncodeToString(key) + "\n")
	cerr := f.Close()
	if err := errors.Join(werr, cerr); err != nil {
		_ = os.Remove(path)
		return nil, fmt.Errorf("secret: %w", err)
	}
	return key, nil
}

// Seal returns nonce||ciphertext.
func (b *Box) Seal(plaintext []byte) ([]byte, error) {
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("secret: %w", err)
	}
	return b.aead.Seal(nonce, nonce, plaintext, nil), nil
}

// Unseal reverses Seal.
func (b *Box) Unseal(sealed []byte) ([]byte, error) {
	n := b.aead.NonceSize()
	if len(sealed) < n+b.aead.Overhead() {
		return nil, errors.New("secret: sealed value too short")
	}
	out, err := b.aead.Open(nil, sealed[:n], sealed[n:], nil)
	if err != nil {
		return nil, errors.New("secret: cannot decrypt (wrong master key or corrupted data)")
	}
	return out, nil
}
```

- [ ] **Step 4: 运行测试，确认通过**

Run: `go test ./hub/secret/`
Expected: `ok  	github.com/tsix2019/omniviewplus/hub/secret`

- [ ] **Step 5: 提交**

```bash
git add hub/secret
git commit -m "feat(hub): add master key handling and AES-GCM secret box"
```

---

### Task 3: 存储核心：打开、迁移、单写协程（`hub/store`）

**Files:**
- Create: `hub/store/store.go`
- Create: `hub/store/migrate.go`
- Create: `hub/store/migrations/0001_init.sql`
- Create: `hub/store/batch.go`（本任务只放空实现，Task 5 整个替换）
- Test: `hub/store/testutil_test.go`、`hub/store/store_test.go`

**Interfaces:**
- Consumes: `clock.Clock`（`Now()`、`NewTicker(d) Ticker`，`Ticker.C()`、`Ticker.Stop()`）、`clock.NewFake(start) *Fake`。
- Produces（前五项是规格第 19 节的签名）：

```go
package store

type Store struct{ /* … */ }
func Open(ctx context.Context, path string, clk clock.Clock) (*Store, error)
func (s *Store) Close() error
func (s *Store) Write(ctx context.Context, fn func(tx *sql.Tx) error) error  // fn 内不得再调用 s.Write（会死锁）
func (s *Store) Reader() *sql.DB
var ErrNotFound = errors.New("store: not found")
var ErrClosed   = errors.New("store: closed")

// 包内（供后续任务使用）
func (s *Store) nowMS() int64                                    // s.clk.Now().UnixMilli()
func (s *Store) submit(ctx context.Context, op writeOp) error    // 把一个操作排进写协程并等待结果
type writeOp struct { ctx context.Context; fn func(tx *sql.Tx) error; raw func(db *sql.DB) error; flush bool; res chan error }
func (s *Store) runTx(ctx context.Context, fn func(tx *sql.Tx) error) error  // 只能在写协程里调用
// Store 的字段：clk clock.Clock、log *slog.Logger、w *sql.DB（写）、r *sql.DB（读）、b batch、wake chan struct{}
// batch.go 必须提供：type batch、func (s *Store) initBatch(ctx) error、func (s *Store) flush(force bool) error

// 测试辅助（testutil_test.go，包内所有测试共用）
const t0 = int64(1_800_000_000_000)                  // 2027-01-15T08:00:00Z，整点
func openTest(t *testing.T) (*Store, *clock.Fake)    // 临时目录里的新库，时钟起点 t0，自动 Close
func mustExec(t *testing.T, st *Store, q string, args ...any)
func queryInt(t *testing.T, st *Store, q string, args ...any) int64
func mustDevice(t *testing.T, st *Store, name string) int64   // 直接插入一行 devices，返回 id
```

写协程的保证（后续任务的测试依赖它）：处理任何一个排队的操作**之前**都会先调用 `s.flush(false)`。因此「`AppendSamples` 之后调用一次 `Write`」能确定性地观察到达到阈值的批次已提交，不需要等待。

迁移之外本任务还加两个触发器：删除 `series` 行时删掉它在三张样本表里的行，删除 `probes` 行时删掉它的探测结果。这样计划 4 删除设备/探测时（外键级联）不会留下孤儿数据，也让保留期可以按序列逐个清理（见文末「规格澄清」第 3 条）。

- [ ] **Step 1: 写测试辅助函数**

`hub/store/testutil_test.go`：

```go
package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

// t0 is 2027-01-15T08:00:00Z, aligned to a full hour.
const t0 = int64(1_800_000_000_000)

func openTest(t *testing.T) (*Store, *clock.Fake) {
	t.Helper()
	clk := clock.NewFake(time.UnixMilli(t0))
	st, err := Open(context.Background(), filepath.Join(t.TempDir(), "ovp.db"), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st, clk
}

func mustExec(t *testing.T, st *Store, q string, args ...any) {
	t.Helper()
	err := st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(q, args...)
		return err
	})
	if err != nil {
		t.Fatalf("exec %q: %v", q, err)
	}
}

func queryInt(t *testing.T, st *Store, q string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := st.Reader().QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatalf("query %q: %v", q, err)
	}
	return n
}

func mustDevice(t *testing.T, st *Store, name string) int64 {
	t.Helper()
	mustExec(t, st, `INSERT INTO devices(name, token_hash, created_at) VALUES(?, ?, ?)`, name, "hash-"+name, t0)
	return queryInt(t, st, `SELECT id FROM devices WHERE name = ?`, name)
}
```

- [ ] **Step 2: 写失败的测试**

`hub/store/store_test.go`：

```go
package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

func TestOpenCreatesCompleteSchema(t *testing.T) {
	st, _ := openTest(t)
	tables := []string{
		"users", "sessions", "api_tokens", "audit_log", "devices", "enroll_tokens",
		"device_inventory", "series", "samples_raw", "samples_1m", "samples_1h",
		"probes", "probe_results_raw", "probe_results_1h", "channels", "alert_rules",
		"alerts", "silences", "settings",
	}
	for _, name := range tables {
		if n := queryInt(t, st, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, name); n != 1 {
			t.Errorf("table %s missing", name)
		}
	}
	for _, idx := range []string{"audit_at", "devices_fp", "alerts_firing", "alerts_fired"} {
		if n := queryInt(t, st, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = ?`, idx); n != 1 {
			t.Errorf("index %s missing", idx)
		}
	}
	if v := queryInt(t, st, `PRAGMA user_version`); v != 1 {
		t.Errorf("user_version = %d, want 1", v)
	}
}

func TestPragmas(t *testing.T) {
	st, _ := openTest(t)
	var mode string
	var fk int
	err := st.Write(context.Background(), func(tx *sql.Tx) error {
		if err := tx.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil {
			return err
		}
		return tx.QueryRow(`PRAGMA foreign_keys`).Scan(&fk)
	})
	if err != nil {
		t.Fatal(err)
	}
	if mode != "wal" || fk != 1 {
		t.Fatalf("writer: journal_mode=%s foreign_keys=%d", mode, fk)
	}
	if queryInt(t, st, `PRAGMA foreign_keys`) != 1 {
		t.Fatal("reader: foreign_keys is off")
	}
	if _, err := st.Reader().Exec(`INSERT INTO settings(key, value) VALUES('x', 'y')`); err == nil {
		t.Fatal("reader pool must be read-only")
	}
}

func TestReopenKeepsDataAndVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ovp.db")
	clk := clock.NewFake(time.UnixMilli(t0))
	st, err := Open(context.Background(), path, clk)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, st, `INSERT INTO settings(key, value) VALUES('k', 'v')`)
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	st, err = Open(context.Background(), path, clk)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if queryInt(t, st, `SELECT COUNT(*) FROM settings WHERE key = 'k'`) != 1 {
		t.Fatal("row lost after reopen")
	}
	if queryInt(t, st, `PRAGMA user_version`) != 1 {
		t.Fatal("user_version changed after reopen")
	}
}

func TestOpenRejectsNewerSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ovp.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`PRAGMA user_version = 99`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if _, err := Open(context.Background(), path, clock.NewFake(time.UnixMilli(t0))); err == nil {
		t.Fatal("want error for a database newer than the binary")
	}
}

func TestConcurrentWritesAreSerialized(t *testing.T) {
	st, _ := openTest(t)
	mustExec(t, st, `INSERT INTO settings(key, value) VALUES('n', '0')`)
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := st.Write(context.Background(), func(tx *sql.Tx) error {
				_, err := tx.Exec(`UPDATE settings SET value = CAST(value AS INTEGER) + 1 WHERE key = 'n'`)
				return err
			})
			if err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if n := queryInt(t, st, `SELECT CAST(value AS INTEGER) FROM settings WHERE key = 'n'`); n != 50 {
		t.Fatalf("counter = %d, want 50", n)
	}
}

func TestWriteRollsBackOnErrorAndPanic(t *testing.T) {
	st, _ := openTest(t)
	boom := errors.New("boom")
	err := st.Write(context.Background(), func(tx *sql.Tx) error {
		if _, err := tx.Exec(`INSERT INTO settings(key, value) VALUES('a', '1')`); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}
	err = st.Write(context.Background(), func(tx *sql.Tx) error {
		if _, err := tx.Exec(`INSERT INTO settings(key, value) VALUES('b', '1')`); err != nil {
			return err
		}
		panic("bad handler")
	})
	if err == nil {
		t.Fatal("want error from panicking write")
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM settings`); n != 0 {
		t.Fatalf("%d rows survived a rollback", n)
	}
	// The writer goroutine must still be alive.
	mustExec(t, st, `INSERT INTO settings(key, value) VALUES('c', '1')`)
}

func TestWriteHonoursCancelledContext(t *testing.T) {
	st, _ := openTest(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := st.Write(ctx, func(tx *sql.Tx) error { return nil })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestCloseIsIdempotentAndBlocksWrites(t *testing.T) {
	st, _ := openTest(t)
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	err := st.Write(context.Background(), func(tx *sql.Tx) error { return nil })
	if !errors.Is(err, ErrClosed) {
		t.Fatalf("err = %v, want ErrClosed", err)
	}
}

func TestDeletingDeviceRemovesItsSamplesAndProbeResults(t *testing.T) {
	st, _ := openTest(t)
	dev := mustDevice(t, st, "a")
	mustExec(t, st, `INSERT INTO series(id, device_id, metric) VALUES(7, ?, 'cpu.usage')`, dev)
	mustExec(t, st, `INSERT INTO samples_raw(series_id, ts, value) VALUES(7, 1, 1)`)
	mustExec(t, st, `INSERT INTO samples_1m(series_id, ts, avg, max, n) VALUES(7, 0, 1, 1, 1)`)
	mustExec(t, st, `INSERT INTO samples_1h(series_id, ts, avg, max, n) VALUES(7, 0, 1, 1, 1)`)
	mustExec(t, st, `INSERT INTO probes(id, device_id, name, kind, target, created_at) VALUES(3, ?, 'web', 'tcp', 'localhost:80', 0)`, dev)
	mustExec(t, st, `INSERT INTO probe_results_raw(probe_id, ts, ok, latency_ms, detail) VALUES(3, 1, 1, 5, '')`)
	mustExec(t, st, `INSERT INTO probe_results_1h(probe_id, ts, ok_count, total, avg_latency_ms) VALUES(3, 0, 1, 1, 5)`)

	mustExec(t, st, `DELETE FROM devices WHERE id = ?`, dev)

	for _, table := range []string{"series", "samples_raw", "samples_1m", "samples_1h", "probes", "probe_results_raw", "probe_results_1h"} {
		if n := queryInt(t, st, `SELECT COUNT(*) FROM `+table); n != 0 {
			t.Errorf("%s still has %d rows after the device was deleted", table, n)
		}
	}
}
```

- [ ] **Step 3: 运行测试，确认失败**

Run: `go test ./hub/store/`
Expected: 编译失败，输出包含 `undefined: Open`。

- [ ] **Step 4: 写迁移脚本 `hub/store/migrations/0001_init.sql`**

表结构逐字取自规格 8.3（去掉了行内注释），末尾追加两个触发器。

```sql
CREATE TABLE users (
  id INTEGER PRIMARY KEY,
  username TEXT NOT NULL UNIQUE,
  password_hash TEXT NOT NULL,
  role TEXT NOT NULL CHECK (role IN ('admin','operator','viewer')),
  totp_secret_enc BLOB,
  must_change_password INTEGER NOT NULL DEFAULT 0,
  disabled INTEGER NOT NULL DEFAULT 0,
  locale TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL
);

CREATE TABLE sessions (
  id_hash TEXT PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL,
  ip TEXT NOT NULL, user_agent TEXT NOT NULL
);

CREATE TABLE api_tokens (
  id INTEGER PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  token_hash TEXT NOT NULL UNIQUE,
  scope TEXT NOT NULL CHECK (scope IN ('read','write')),
  expires_at INTEGER,
  last_used_at INTEGER,
  created_at INTEGER NOT NULL
);

CREATE TABLE audit_log (
  id INTEGER PRIMARY KEY,
  at INTEGER NOT NULL,
  user_id INTEGER, username TEXT NOT NULL,
  ip TEXT NOT NULL,
  action TEXT NOT NULL,
  target TEXT NOT NULL,
  detail TEXT NOT NULL
);
CREATE INDEX audit_at ON audit_log(at);

CREATE TABLE devices (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  token_hash TEXT NOT NULL UNIQUE,
  fingerprint TEXT NOT NULL DEFAULT '',
  grp TEXT NOT NULL DEFAULT '',
  note TEXT NOT NULL DEFAULT '',
  hostname TEXT NOT NULL DEFAULT '',
  os TEXT NOT NULL DEFAULT '', arch TEXT NOT NULL DEFAULT '',
  platform TEXT NOT NULL DEFAULT '', kernel TEXT NOT NULL DEFAULT '',
  agent_version TEXT NOT NULL DEFAULT '',
  install_type TEXT NOT NULL DEFAULT '',
  unsupported TEXT NOT NULL DEFAULT '[]',
  last_seen INTEGER NOT NULL DEFAULT 0,
  last_ip TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL
);
CREATE INDEX devices_fp ON devices(fingerprint) WHERE fingerprint <> '';

CREATE TABLE enroll_tokens (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  token_hash TEXT NOT NULL UNIQUE,
  grp TEXT NOT NULL DEFAULT '',
  expires_at INTEGER,
  max_uses INTEGER NOT NULL DEFAULT 0,
  uses INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
);

CREATE TABLE device_inventory (
  device_id INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  kind TEXT NOT NULL CHECK (kind IN ('hardware','netinfo')),
  json TEXT NOT NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (device_id, kind)
);

CREATE TABLE series (
  id INTEGER PRIMARY KEY,
  device_id INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  metric TEXT NOT NULL,
  label TEXT NOT NULL DEFAULT '',
  last_ts INTEGER NOT NULL DEFAULT 0,
  last_value REAL NOT NULL DEFAULT 0,
  UNIQUE (device_id, metric, label)
);

CREATE TABLE samples_raw (
  series_id INTEGER NOT NULL, ts INTEGER NOT NULL, value REAL NOT NULL,
  PRIMARY KEY (series_id, ts)
) WITHOUT ROWID;

CREATE TABLE samples_1m (
  series_id INTEGER NOT NULL, ts INTEGER NOT NULL,
  avg REAL NOT NULL, max REAL NOT NULL, n INTEGER NOT NULL,
  PRIMARY KEY (series_id, ts)
) WITHOUT ROWID;

CREATE TABLE samples_1h (
  series_id INTEGER NOT NULL, ts INTEGER NOT NULL,
  avg REAL NOT NULL, max REAL NOT NULL, n INTEGER NOT NULL,
  PRIMARY KEY (series_id, ts)
) WITHOUT ROWID;

CREATE TABLE probes (
  id INTEGER PRIMARY KEY,
  device_id INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('http','tcp','process')),
  target TEXT NOT NULL,
  interval_sec INTEGER NOT NULL DEFAULT 60,
  timeout_sec INTEGER NOT NULL DEFAULT 10,
  expect TEXT NOT NULL DEFAULT '',
  expect_status INTEGER NOT NULL DEFAULT 0,
  severity TEXT NOT NULL DEFAULT 'warning',
  enabled INTEGER NOT NULL DEFAULT 1,
  last_ok INTEGER,
  last_checked_at INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
);

CREATE TABLE probe_results_raw (
  probe_id INTEGER NOT NULL, ts INTEGER NOT NULL,
  ok INTEGER NOT NULL, latency_ms INTEGER NOT NULL, detail TEXT NOT NULL,
  PRIMARY KEY (probe_id, ts)
) WITHOUT ROWID;

CREATE TABLE probe_results_1h (
  probe_id INTEGER NOT NULL, ts INTEGER NOT NULL,
  ok_count INTEGER NOT NULL, total INTEGER NOT NULL, avg_latency_ms REAL NOT NULL,
  PRIMARY KEY (probe_id, ts)
) WITHOUT ROWID;

CREATE TABLE channels (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL UNIQUE,
  type TEXT NOT NULL,
  config_enc BLOB NOT NULL,
  enabled INTEGER NOT NULL DEFAULT 1,
  min_severity TEXT NOT NULL DEFAULT 'info',
  created_at INTEGER NOT NULL
);

CREATE TABLE alert_rules (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  scope_type TEXT NOT NULL CHECK (scope_type IN ('global','group','device')),
  scope_value TEXT NOT NULL DEFAULT '',
  kind TEXT NOT NULL CHECK (kind IN ('offline','metric','probe')),
  metric TEXT NOT NULL DEFAULT '',
  label TEXT NOT NULL DEFAULT '*',
  op TEXT NOT NULL DEFAULT '>' CHECK (op IN ('>','<')),
  threshold REAL NOT NULL DEFAULT 0,
  recover_threshold REAL,
  duration_sec INTEGER NOT NULL DEFAULT 0,
  severity TEXT NOT NULL DEFAULT 'warning' CHECK (severity IN ('info','warning','critical')),
  repeat_sec INTEGER NOT NULL DEFAULT 1800,
  channel_ids TEXT NOT NULL DEFAULT '[]',
  enabled INTEGER NOT NULL DEFAULT 1,
  created_at INTEGER NOT NULL
);

CREATE TABLE alerts (
  id INTEGER PRIMARY KEY,
  rule_id INTEGER,
  device_id INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  key TEXT NOT NULL,
  kind TEXT NOT NULL, severity TEXT NOT NULL,
  title TEXT NOT NULL, detail TEXT NOT NULL,
  value REAL,
  fired_at INTEGER NOT NULL,
  resolved_at INTEGER,
  last_notified_at INTEGER NOT NULL DEFAULT 0,
  acked_by TEXT NOT NULL DEFAULT '', acked_at INTEGER
);
CREATE UNIQUE INDEX alerts_firing ON alerts(key) WHERE resolved_at IS NULL;
CREATE INDEX alerts_fired ON alerts(fired_at);

CREATE TABLE silences (
  id INTEGER PRIMARY KEY,
  scope_type TEXT NOT NULL CHECK (scope_type IN ('global','group','device')),
  scope_value TEXT NOT NULL DEFAULT '',
  starts_at INTEGER NOT NULL, ends_at INTEGER NOT NULL,
  reason TEXT NOT NULL DEFAULT '',
  created_by TEXT NOT NULL, created_at INTEGER NOT NULL
);

CREATE TABLE settings (
  key TEXT PRIMARY KEY, value TEXT NOT NULL
);

-- Sample and probe-result tables carry no foreign keys (they are the hot
-- write path), so their rows are removed by these triggers when the owning
-- series or probe row goes away, including through ON DELETE CASCADE.
CREATE TRIGGER series_delete_samples AFTER DELETE ON series BEGIN
  DELETE FROM samples_raw WHERE series_id = OLD.id;
  DELETE FROM samples_1m WHERE series_id = OLD.id;
  DELETE FROM samples_1h WHERE series_id = OLD.id;
END;

CREATE TRIGGER probes_delete_results AFTER DELETE ON probes BEGIN
  DELETE FROM probe_results_raw WHERE probe_id = OLD.id;
  DELETE FROM probe_results_1h WHERE probe_id = OLD.id;
END;
```

- [ ] **Step 5: 实现 `hub/store/migrate.go`**

```go
package store

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

type migration struct {
	version int
	name    string
	sql     string
}

// loadMigrations reads migrations/NNNN_name.sql and checks that the versions
// are exactly 1..N.
func loadMigrations() ([]migration, error) {
	entries, err := migrationFS.ReadDir("migrations")
	if err != nil {
		return nil, err
	}
	var ms []migration
	for _, e := range entries {
		num, _, ok := strings.Cut(e.Name(), "_")
		if !ok {
			return nil, fmt.Errorf("store: bad migration file name %q", e.Name())
		}
		v, err := strconv.Atoi(num)
		if err != nil {
			return nil, fmt.Errorf("store: bad migration file name %q", e.Name())
		}
		data, err := migrationFS.ReadFile("migrations/" + e.Name())
		if err != nil {
			return nil, err
		}
		ms = append(ms, migration{version: v, name: e.Name(), sql: string(data)})
	}
	sort.Slice(ms, func(i, j int) bool { return ms[i].version < ms[j].version })
	for i, m := range ms {
		if m.version != i+1 {
			return nil, fmt.Errorf("store: migration %s breaks the 1..N sequence", m.name)
		}
	}
	return ms, nil
}

// migrate applies every migration newer than PRAGMA user_version, each in its
// own transaction. Migrations are forward-only.
func migrate(ctx context.Context, db *sql.DB) error {
	ms, err := loadMigrations()
	if err != nil {
		return err
	}
	var cur int
	if err := db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&cur); err != nil {
		return fmt.Errorf("store: read schema version: %w", err)
	}
	if cur > len(ms) {
		return fmt.Errorf("store: database schema version %d is newer than this binary supports (%d)", cur, len(ms))
	}
	for _, m := range ms[cur:] {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, m.sql); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("store: migration %s: %w", m.name, err)
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, m.version)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("store: migration %s: %w", m.name, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("store: migration %s: %w", m.name, err)
		}
	}
	return nil
}
```

- [ ] **Step 6: 写 `hub/store/batch.go` 的空实现**

Task 5 会整个替换这个文件；现在只需要让写协程能编译。

```go
package store

import "context"

// batch buffers samples, probe results and last-seen updates between commits.
type batch struct{}

// initBatch prepares the buffers and loads the series cache.
func (s *Store) initBatch(ctx context.Context) error { return nil }

// flush commits buffered rows. Without force it only commits once the size
// or age threshold is reached. It runs on the writer goroutine.
func (s *Store) flush(force bool) error { return nil }
```

- [ ] **Step 7: 实现 `hub/store/store.go`**

```go
// Package store is the hub's SQLite persistence layer. Every write goes
// through one writer goroutine; reads use a separate read-only pool.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

const (
	flushInterval = time.Second
	batchMax      = 5000
	readerConns   = 4

	basePragmas = "_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)"
	writerDSN   = basePragmas + "&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_txlock=immediate"
	readerDSN   = basePragmas + "&_pragma=query_only(1)"
)

var (
	ErrNotFound = errors.New("store: not found")
	ErrClosed   = errors.New("store: closed")
)

type Store struct {
	clk clock.Clock
	log *slog.Logger
	w   *sql.DB // single connection, used only by the writer goroutine
	r   *sql.DB // read-only pool

	ops  chan writeOp
	wake chan struct{} // nudges the writer when a batch is full
	quit chan struct{}
	done chan struct{}

	closeOnce sync.Once
	closeErr  error

	b batch
}

// writeOp is one unit of work for the writer goroutine. Exactly one of fn,
// raw and flush is set.
type writeOp struct {
	ctx   context.Context
	fn    func(tx *sql.Tx) error // runs inside a transaction
	raw   func(db *sql.DB) error // runs outside a transaction (VACUUM INTO)
	flush bool                   // force-commit the buffered batch
	res   chan error
}

// Open opens (creating and migrating if necessary) the database at path.
func Open(ctx context.Context, path string, clk clock.Clock) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	w, err := sql.Open("sqlite", path+"?"+writerDSN)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	w.SetMaxOpenConns(1)
	if err := migrate(ctx, w); err != nil {
		_ = w.Close()
		return nil, err
	}
	_ = os.Chmod(path, 0o600)

	r, err := sql.Open("sqlite", path+"?"+readerDSN)
	if err != nil {
		_ = w.Close()
		return nil, fmt.Errorf("store: %w", err)
	}
	r.SetMaxOpenConns(readerConns)

	s := &Store{
		clk:  clk,
		log:  slog.Default(),
		w:    w,
		r:    r,
		ops:  make(chan writeOp, 64),
		wake: make(chan struct{}, 1),
		quit: make(chan struct{}),
		done: make(chan struct{}),
	}
	if err := s.initBatch(ctx); err != nil {
		_ = r.Close()
		_ = w.Close()
		return nil, fmt.Errorf("store: %w", err)
	}
	go s.loop()
	return s, nil
}

// Close flushes buffered rows, stops the writer and closes the database.
func (s *Store) Close() error {
	s.closeOnce.Do(func() {
		close(s.quit)
		<-s.done
		s.closeErr = errors.Join(s.r.Close(), s.w.Close())
	})
	return s.closeErr
}

// Reader returns the read-only connection pool.
func (s *Store) Reader() *sql.DB { return s.r }

// Write runs fn in a transaction on the writer goroutine. fn must not call
// Write (or any Store method that writes) itself.
func (s *Store) Write(ctx context.Context, fn func(tx *sql.Tx) error) error {
	return s.submit(ctx, writeOp{fn: fn})
}

func (s *Store) nowMS() int64 { return s.clk.Now().UnixMilli() }

func (s *Store) submit(ctx context.Context, op writeOp) error {
	op.ctx = ctx
	op.res = make(chan error, 1)
	select {
	case <-s.quit:
		return ErrClosed
	default:
	}
	select {
	case s.ops <- op:
	case <-ctx.Done():
		return ctx.Err()
	case <-s.quit:
		return ErrClosed
	}
	select {
	case err := <-op.res:
		return err
	case <-s.done:
		select {
		case err := <-op.res:
			return err
		default:
			return ErrClosed
		}
	}
}

func (s *Store) loop() {
	defer close(s.done)
	t := s.clk.NewTicker(flushInterval)
	defer t.Stop()
	for {
		select {
		case op := <-s.ops:
			_ = s.flush(false)
			s.handle(op)
		case <-t.C():
		case <-s.wake:
		case <-s.quit:
			for {
				select {
				case op := <-s.ops:
					s.handle(op)
					continue
				default:
				}
				break
			}
			_ = s.flush(true)
			return
		}
		_ = s.flush(false)
	}
}

func (s *Store) handle(op writeOp) {
	switch {
	case op.flush:
		op.res <- s.flush(true)
	case op.raw != nil:
		if err := s.flush(true); err != nil {
			op.res <- err
			return
		}
		op.res <- op.raw(s.w)
	default:
		op.res <- s.runTx(op.ctx, op.fn)
	}
}

// runTx must only be called on the writer goroutine.
func (s *Store) runTx(ctx context.Context, fn func(tx *sql.Tx) error) (err error) {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback()
			err = fmt.Errorf("store: panic in write: %v", p)
		}
	}()
	if err = fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}
```

- [ ] **Step 8: 整理依赖并运行测试**

Run: `go mod tidy && go test ./hub/store/`
Expected: `ok  	github.com/tsix2019/omniviewplus/hub/store`

- [ ] **Step 9: 提交**

```bash
git add hub/store go.mod go.sum
git commit -m "feat(hub): add SQLite store with full schema and single-writer loop"
```

---

### Task 4: 设备、注册登记、设置、清单（`hub/store`）

**Files:**
- Create: `hub/store/devices.go`
- Create: `hub/store/misc.go`
- Test: `hub/store/devices_test.go`

**Interfaces:**
- Consumes（Task 3）：`(*Store).Write(ctx, fn func(tx *sql.Tx) error) error`、`(*Store).Reader() *sql.DB`、字段 `s.r *sql.DB`（只读池）、`(*Store).nowMS() int64`、`ErrNotFound`；测试辅助 `openTest(t) (*Store, *clock.Fake)`、`mustExec`、`queryInt`、常量 `t0`。`ovpv1.Hello` 的 getter：`GetHostname()`、`GetOs()`、`GetArch()`、`GetPlatform()`、`GetKernel()`、`GetAgentVersion()`、`GetInstallType()`、`GetUnsupportedMetrics()`。
- Produces（除标注「新增」的以外都是规格第 19 节的签名）：

```go
type Device struct {
    ID                                   int64
    Name, Group, Note                    string
    Fingerprint                          string
    Hostname, OS, Arch, Platform, Kernel string
    AgentVersion, InstallType            string
    Unsupported                          []string   // 永不为 nil
    LastSeen                             int64
    LastIP                               string
    CreatedAt                            int64
}
func (s *Store) CreateDevice(ctx context.Context, name, group, tokenHash, fingerprint string) (int64, error)
func (s *Store) DeviceByTokenHash(ctx context.Context, tokenHash string) (*Device, error)   // 找不到返回 ErrNotFound
func (s *Store) DeviceByFingerprint(ctx context.Context, fp string) (*Device, error)         // fp 为空或找不到返回 ErrNotFound
func (s *Store) GetDevice(ctx context.Context, id int64) (*Device, error)
func (s *Store) ListDevices(ctx context.Context) ([]Device, error)                           // 按 id 升序
func (s *Store) UpdateDeviceHello(ctx context.Context, id int64, h *ovpv1.Hello, ip string) error
func (s *Store) SaveInventory(ctx context.Context, deviceID int64, kind string, json []byte) error  // kind: hardware | netinfo
func (s *Store) GetSetting(ctx context.Context, key string) (string, bool, error)
func (s *Store) SetSetting(ctx context.Context, key, value string) error

// 新增（供 hub/ingest 的注册令牌流程使用）
var ErrEnrollExpired   = errors.New("store: enroll token expired")
var ErrEnrollExhausted = errors.New("store: enroll token exhausted")
type EnrollParams struct { EnrollHash, Fingerprint, Name, NewTokenHash string }
type EnrollResult struct { DeviceID int64; Created bool }
// EnrollTokenUsable 在握手阶段预检：令牌不存在返回 ErrNotFound，过期返回 ErrEnrollExpired。
func (s *Store) EnrollTokenUsable(ctx context.Context, enrollHash string) error
// EnrollDevice 在一个事务里完成登记：指纹已登记 → 只把该设备的 token_hash 换成 NewTokenHash（不计次数）；
// 否则检查 max_uses（用尽返回 ErrEnrollExhausted），新建设备（分组取令牌的 grp）并把 uses 加 1。
func (s *Store) EnrollDevice(ctx context.Context, p EnrollParams) (EnrollResult, error)
```

- [ ] **Step 1: 写失败的测试**

`hub/store/devices_test.go`：

```go
package store

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

func second[T any](_ T, err error) error { return err }

func TestDeviceCRUD(t *testing.T) {
	st, clk := openTest(t)
	ctx := context.Background()

	id, err := st.CreateDevice(ctx, "web-1", "prod", "hash-1", "fp-1")
	if err != nil {
		t.Fatal(err)
	}
	d, err := st.GetDevice(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != "web-1" || d.Group != "prod" || d.Fingerprint != "fp-1" || d.CreatedAt != t0 {
		t.Fatalf("unexpected device: %+v", d)
	}
	if d.Unsupported == nil || len(d.Unsupported) != 0 {
		t.Fatalf("Unsupported = %#v, want empty non-nil slice", d.Unsupported)
	}

	if byTok, err := st.DeviceByTokenHash(ctx, "hash-1"); err != nil || byTok.ID != id {
		t.Fatalf("DeviceByTokenHash = %+v, %v", byTok, err)
	}
	if byFP, err := st.DeviceByFingerprint(ctx, "fp-1"); err != nil || byFP.ID != id {
		t.Fatalf("DeviceByFingerprint = %+v, %v", byFP, err)
	}
	for name, err := range map[string]error{
		"GetDevice":           second(st.GetDevice(ctx, 999)),
		"DeviceByTokenHash":   second(st.DeviceByTokenHash(ctx, "nope")),
		"DeviceByFingerprint": second(st.DeviceByFingerprint(ctx, "nope")),
		"empty fingerprint":   second(st.DeviceByFingerprint(ctx, "")),
	} {
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: err = %v, want ErrNotFound", name, err)
		}
	}

	if _, err := st.CreateDevice(ctx, "dup", "", "hash-1", ""); err == nil {
		t.Error("duplicate token hash must fail")
	}

	clk.Advance(5 * time.Second)
	hello := &ovpv1.Hello{
		Protocol: 1, AgentVersion: "0.1.0", InstallType: "binary", Hostname: "web-1.local",
		Os: "linux", Arch: "amd64", Platform: "ubuntu 24.04", Kernel: "6.8.0",
		UnsupportedMetrics: []string{"diskio.busy"},
	}
	if err := st.UpdateDeviceHello(ctx, id, hello, "203.0.113.5"); err != nil {
		t.Fatal(err)
	}
	d, _ = st.GetDevice(ctx, id)
	if d.Hostname != "web-1.local" || d.OS != "linux" || d.Arch != "amd64" || d.Platform != "ubuntu 24.04" ||
		d.Kernel != "6.8.0" || d.AgentVersion != "0.1.0" || d.InstallType != "binary" || d.LastIP != "203.0.113.5" {
		t.Fatalf("hello not applied: %+v", d)
	}
	if !reflect.DeepEqual(d.Unsupported, []string{"diskio.busy"}) {
		t.Fatalf("Unsupported = %v", d.Unsupported)
	}
	if d.LastSeen != t0+5000 {
		t.Fatalf("LastSeen = %d, want %d", d.LastSeen, t0+5000)
	}
	if err := st.UpdateDeviceHello(ctx, 999, hello, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}

	if _, err := st.CreateDevice(ctx, "db-1", "", "hash-2", ""); err != nil {
		t.Fatal(err)
	}
	list, err := st.ListDevices(ctx)
	if err != nil || len(list) != 2 || list[0].Name != "web-1" || list[1].Name != "db-1" {
		t.Fatalf("ListDevices = %+v, %v", list, err)
	}
}

func TestEnrollDevice(t *testing.T) {
	st, clk := openTest(t)
	ctx := context.Background()
	mustExec(t, st, `INSERT INTO enroll_tokens(name, token_hash, grp, max_uses, created_at) VALUES('lab', 'enr-1', 'lab', 2, ?)`, t0)
	mustExec(t, st, `INSERT INTO enroll_tokens(name, token_hash, expires_at, created_at) VALUES('old', 'enr-old', ?, ?)`, t0+1000, t0)

	if err := st.EnrollTokenUsable(ctx, "enr-1"); err != nil {
		t.Fatal(err)
	}
	if err := st.EnrollTokenUsable(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}

	// First machine: a new device in the token's group.
	r1, err := st.EnrollDevice(ctx, EnrollParams{EnrollHash: "enr-1", Fingerprint: "fp-a", Name: "a", NewTokenHash: "dev-a1"})
	if err != nil || !r1.Created {
		t.Fatalf("first enroll = %+v, %v", r1, err)
	}
	d, _ := st.GetDevice(ctx, r1.DeviceID)
	if d.Name != "a" || d.Group != "lab" || d.Fingerprint != "fp-a" {
		t.Fatalf("enrolled device = %+v", d)
	}

	// Same machine again: same device, token rotated, use not counted.
	r2, err := st.EnrollDevice(ctx, EnrollParams{EnrollHash: "enr-1", Fingerprint: "fp-a", Name: "ignored", NewTokenHash: "dev-a2"})
	if err != nil || r2.Created || r2.DeviceID != r1.DeviceID {
		t.Fatalf("re-enroll = %+v, %v", r2, err)
	}
	if _, err := st.DeviceByTokenHash(ctx, "dev-a1"); !errors.Is(err, ErrNotFound) {
		t.Fatal("old device token must stop working after re-enroll")
	}
	if got, err := st.DeviceByTokenHash(ctx, "dev-a2"); err != nil || got.Name != "a" {
		t.Fatalf("new token lookup = %+v, %v", got, err)
	}
	if n := queryInt(t, st, `SELECT uses FROM enroll_tokens WHERE token_hash = 'enr-1'`); n != 1 {
		t.Fatalf("uses = %d, want 1", n)
	}

	// Second machine uses the last slot; a third is refused, but known machines still work.
	if r, err := st.EnrollDevice(ctx, EnrollParams{EnrollHash: "enr-1", Fingerprint: "fp-b", Name: "b", NewTokenHash: "dev-b1"}); err != nil || !r.Created {
		t.Fatalf("second machine = %+v, %v", r, err)
	}
	if _, err := st.EnrollDevice(ctx, EnrollParams{EnrollHash: "enr-1", Fingerprint: "fp-c", Name: "c", NewTokenHash: "dev-c1"}); !errors.Is(err, ErrEnrollExhausted) {
		t.Fatalf("err = %v, want ErrEnrollExhausted", err)
	}
	if _, err := st.EnrollDevice(ctx, EnrollParams{EnrollHash: "enr-1", Fingerprint: "fp-b", Name: "b", NewTokenHash: "dev-b2"}); err != nil {
		t.Fatalf("known machine with exhausted token: %v", err)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM devices`); n != 2 {
		t.Fatalf("devices = %d, want 2", n)
	}

	// Expiry.
	clk.Advance(2 * time.Second)
	if err := st.EnrollTokenUsable(ctx, "enr-old"); !errors.Is(err, ErrEnrollExpired) {
		t.Fatalf("err = %v, want ErrEnrollExpired", err)
	}
	if _, err := st.EnrollDevice(ctx, EnrollParams{EnrollHash: "enr-old", Fingerprint: "fp-z", Name: "z", NewTokenHash: "dev-z"}); !errors.Is(err, ErrEnrollExpired) {
		t.Fatalf("err = %v, want ErrEnrollExpired", err)
	}
	if _, err := st.EnrollDevice(ctx, EnrollParams{EnrollHash: "missing", Fingerprint: "fp-z", Name: "z", NewTokenHash: "dev-z"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestSettings(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	if _, ok, err := st.GetSetting(ctx, "update.latest"); err != nil || ok {
		t.Fatalf("missing key: ok=%v err=%v", ok, err)
	}
	if err := st.SetSetting(ctx, "update.latest", "0.2.0"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting(ctx, "update.latest", "0.3.0"); err != nil {
		t.Fatal(err)
	}
	if v, ok, err := st.GetSetting(ctx, "update.latest"); err != nil || !ok || v != "0.3.0" {
		t.Fatalf("got %q ok=%v err=%v", v, ok, err)
	}
}

func TestSaveInventory(t *testing.T) {
	st, clk := openTest(t)
	ctx := context.Background()
	id, _ := st.CreateDevice(ctx, "a", "", "h", "")
	if err := st.SaveInventory(ctx, id, "hardware", []byte(`{"cpu":{"cores":4}}`)); err != nil {
		t.Fatal(err)
	}
	clk.Advance(time.Minute)
	if err := st.SaveInventory(ctx, id, "hardware", []byte(`{"cpu":{"cores":8}}`)); err != nil {
		t.Fatal(err)
	}
	var doc string
	var updated int64
	if err := st.Reader().QueryRow(`SELECT json, updated_at FROM device_inventory WHERE device_id = ? AND kind = 'hardware'`, id).Scan(&doc, &updated); err != nil {
		t.Fatal(err)
	}
	if doc != `{"cpu":{"cores":8}}` || updated != t0+60000 {
		t.Fatalf("got %s at %d", doc, updated)
	}
	if err := st.SaveInventory(ctx, id, "bogus", []byte(`{}`)); err == nil {
		t.Error("unknown kind must fail")
	}
	if err := st.SaveInventory(ctx, 999, "netinfo", []byte(`{}`)); err == nil {
		t.Error("unknown device must fail")
	}
}
```

- [ ] **Step 2: 运行测试，确认失败**

Run: `go test ./hub/store/ -run 'TestDeviceCRUD|TestEnrollDevice|TestSettings|TestSaveInventory'`
Expected: 编译失败，输出包含 `st.CreateDevice undefined`。

- [ ] **Step 3: 实现 `hub/store/devices.go`**

```go
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

type Device struct {
	ID                                   int64
	Name, Group, Note                    string
	Fingerprint                          string
	Hostname, OS, Arch, Platform, Kernel string
	AgentVersion, InstallType            string
	Unsupported                          []string
	LastSeen                             int64 // Unix milliseconds
	LastIP                               string
	CreatedAt                            int64
}

const deviceCols = `id, name, grp, note, fingerprint, hostname, os, arch, platform, kernel,
	agent_version, install_type, unsupported, last_seen, last_ip, created_at`

type rowScanner interface{ Scan(dest ...any) error }

func scanDevice(rs rowScanner) (*Device, error) {
	var d Device
	var unsupported string
	err := rs.Scan(&d.ID, &d.Name, &d.Group, &d.Note, &d.Fingerprint, &d.Hostname, &d.OS, &d.Arch,
		&d.Platform, &d.Kernel, &d.AgentVersion, &d.InstallType, &unsupported, &d.LastSeen, &d.LastIP, &d.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if json.Unmarshal([]byte(unsupported), &d.Unsupported) != nil || d.Unsupported == nil {
		d.Unsupported = []string{}
	}
	return &d, nil
}

func (s *Store) CreateDevice(ctx context.Context, name, group, tokenHash, fingerprint string) (int64, error) {
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO devices(name, grp, token_hash, fingerprint, created_at) VALUES(?, ?, ?, ?, ?)`,
			name, group, tokenHash, fingerprint, s.nowMS())
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

func (s *Store) DeviceByTokenHash(ctx context.Context, tokenHash string) (*Device, error) {
	return scanDevice(s.r.QueryRowContext(ctx, `SELECT `+deviceCols+` FROM devices WHERE token_hash = ?`, tokenHash))
}

func (s *Store) DeviceByFingerprint(ctx context.Context, fp string) (*Device, error) {
	if fp == "" {
		return nil, ErrNotFound
	}
	return scanDevice(s.r.QueryRowContext(ctx,
		`SELECT `+deviceCols+` FROM devices WHERE fingerprint = ? ORDER BY id LIMIT 1`, fp))
}

func (s *Store) GetDevice(ctx context.Context, id int64) (*Device, error) {
	return scanDevice(s.r.QueryRowContext(ctx, `SELECT `+deviceCols+` FROM devices WHERE id = ?`, id))
}

func (s *Store) ListDevices(ctx context.Context) ([]Device, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT `+deviceCols+` FROM devices ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Device
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
	}
	return out, rows.Err()
}

// UpdateDeviceHello records what the agent reported in its Hello frame and
// marks the device as seen now.
func (s *Store) UpdateDeviceHello(ctx context.Context, id int64, h *ovpv1.Hello, ip string) error {
	unsupported := h.GetUnsupportedMetrics()
	if unsupported == nil {
		unsupported = []string{}
	}
	uj, err := json.Marshal(unsupported)
	if err != nil {
		return err
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE devices SET hostname = ?, os = ?, arch = ?, platform = ?, kernel = ?,
			agent_version = ?, install_type = ?, unsupported = ?, last_seen = MAX(last_seen, ?), last_ip = ?
			WHERE id = ?`,
			h.GetHostname(), h.GetOs(), h.GetArch(), h.GetPlatform(), h.GetKernel(),
			h.GetAgentVersion(), h.GetInstallType(), string(uj), s.nowMS(), ip, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

var (
	ErrEnrollExpired   = errors.New("store: enroll token expired")
	ErrEnrollExhausted = errors.New("store: enroll token exhausted")
)

type EnrollParams struct {
	EnrollHash   string // SHA-256 hex of the enroll token
	Fingerprint  string
	Name         string // display name for a newly created device
	NewTokenHash string // hash of the device token that will be issued
}

type EnrollResult struct {
	DeviceID int64
	Created  bool
}

// EnrollTokenUsable is the cheap pre-check done during the HTTP handshake.
func (s *Store) EnrollTokenUsable(ctx context.Context, enrollHash string) error {
	var expires sql.NullInt64
	err := s.r.QueryRowContext(ctx, `SELECT expires_at FROM enroll_tokens WHERE token_hash = ?`, enrollHash).Scan(&expires)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if expires.Valid && expires.Int64 <= s.nowMS() {
		return ErrEnrollExpired
	}
	return nil
}

// EnrollDevice binds a machine fingerprint to a device using an enroll
// token. A known fingerprint keeps its device and only gets a new token; an
// unknown one creates a device and consumes one use of the enroll token.
func (s *Store) EnrollDevice(ctx context.Context, p EnrollParams) (EnrollResult, error) {
	var out EnrollResult
	err := s.Write(ctx, func(tx *sql.Tx) error {
		out = EnrollResult{}
		now := s.nowMS()
		var tokenID, maxUses, uses int64
		var grp string
		var expires sql.NullInt64
		err := tx.QueryRowContext(ctx,
			`SELECT id, grp, expires_at, max_uses, uses FROM enroll_tokens WHERE token_hash = ?`, p.EnrollHash).
			Scan(&tokenID, &grp, &expires, &maxUses, &uses)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if expires.Valid && expires.Int64 <= now {
			return ErrEnrollExpired
		}

		var devID int64
		err = tx.QueryRowContext(ctx,
			`SELECT id FROM devices WHERE fingerprint = ? ORDER BY id LIMIT 1`, p.Fingerprint).Scan(&devID)
		switch {
		case err == nil:
			if _, err := tx.ExecContext(ctx, `UPDATE devices SET token_hash = ? WHERE id = ?`, p.NewTokenHash, devID); err != nil {
				return err
			}
			out = EnrollResult{DeviceID: devID}
			return nil
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}

		if maxUses > 0 && uses >= maxUses {
			return ErrEnrollExhausted
		}
		res, err := tx.ExecContext(ctx,
			`INSERT INTO devices(name, grp, token_hash, fingerprint, created_at) VALUES(?, ?, ?, ?, ?)`,
			p.Name, grp, p.NewTokenHash, p.Fingerprint, now)
		if err != nil {
			return err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE enroll_tokens SET uses = uses + 1 WHERE id = ?`, tokenID); err != nil {
			return err
		}
		out = EnrollResult{DeviceID: id, Created: true}
		return nil
	})
	if err != nil {
		return EnrollResult{}, err
	}
	return out, nil
}
```

- [ ] **Step 4: 实现 `hub/store/misc.go`**

```go
package store

import (
	"context"
	"database/sql"
	"errors"
)

// SaveInventory stores the latest hardware or netinfo document of a device.
func (s *Store) SaveInventory(ctx context.Context, deviceID int64, kind string, doc []byte) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO device_inventory(device_id, kind, json, updated_at) VALUES(?, ?, ?, ?)
			ON CONFLICT(device_id, kind) DO UPDATE SET json = excluded.json, updated_at = excluded.updated_at`,
			deviceID, kind, string(doc), s.nowMS())
		return err
	})
}

func (s *Store) GetSetting(ctx context.Context, key string) (string, bool, error) {
	var v string
	err := s.r.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return v, true, nil
}

func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO settings(key, value) VALUES(?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
		return err
	})
}
```

- [ ] **Step 5: 运行测试，确认通过**

Run: `go test ./hub/store/`
Expected: `ok  	github.com/tsix2019/omniviewplus/hub/store`

- [ ] **Step 6: 提交**

```bash
git add hub/store
git commit -m "feat(hub): add device, enrollment, settings and inventory storage"
```

---

### Task 5: 样本写入路径与序列缓存（`hub/store/batch.go`）

**Files:**
- Modify: `hub/store/batch.go`（整个文件替换 Task 3 的空实现）
- Test: `hub/store/batch_test.go`

**Interfaces:**
- Consumes（Task 3）：`Store` 的字段 `clk clock.Clock`、`log *slog.Logger`、`r *sql.DB`、`b batch`、`wake chan struct{}`；常量 `flushInterval = time.Second`、`batchMax = 5000`；`(*Store).runTx(ctx, fn func(tx *sql.Tx) error) error`（只能在写协程里调用）；`(*Store).submit(ctx, writeOp{flush: true}) error`；写协程在处理每个排队操作之前和每次被唤醒之后调用 `s.flush(false)`，`Close` 时调用 `s.flush(true)`。测试辅助 `openTest`、`mustExec`、`queryInt`、`mustDevice`、`t0`。
- Produces（除标注「新增」的以外都是规格第 19 节的签名）：

```go
type SamplePoint struct { DeviceID int64; Metric, Label string; TS int64; Value float64 }
func (s *Store) AppendSamples(points []SamplePoint)          // 异步入队
func (s *Store) TouchDevice(id int64, tsMS int64)            // 异步，合并进下一批；同一设备取最大值
func (s *Store) Flush(ctx context.Context) error             // 强制提交当前缓冲
type Latest struct{ Metric, Label string; TS int64; Value float64 }
func (s *Store) LatestByDevice(ctx context.Context, deviceID int64) ([]Latest, error)  // 读库，按 metric、label 排序
func (s *Store) LatestValue(deviceID int64, metric, label string) (Latest, bool)       // 读内存缓存
func (s *Store) LatestLabels(deviceID int64, metric string) []Latest                   // 读内存缓存，按 label 排序

// 新增
func (s *Store) ForgetDevice(deviceID int64)          // 丢弃某设备的序列缓存；删除设备的代码在提交后调用
func (s *Store) SetSampleWritesPaused(paused bool)    // 磁盘保护：暂停后样本和探测结果批次被丢弃，last_seen 照常更新
func (s *Store) SampleWritesPaused() bool
func (s *Store) TakeRawDirtyMin() (tsMS int64, ok bool)  // 自上次调用以来写入 samples_raw 的最小时间戳（降采样用）

// 包内（Task 6 使用）
type probeRow struct { deviceID, probeID, ts int64; ok bool; latencyMS uint32; detail string }
// s.b.mu 保护 s.b.probes []probeRow；往里追加即可，flush 会连同样本一起提交。
// 提交规则：只写 probes 表中属于该 deviceID 的 probe_id；同时更新 probes.last_ok / last_checked_at。
const pendingMax = 200000   // 样本或探测结果缓冲各自的上限，超出的丢弃并记日志
```

行为要点：

- 提交时机：缓冲的样本数 ≥ 5000，或距上次提交 ≥ 1 秒（用 `s.clk.Now()` 判断），或被 `Flush`/`Close` 强制。
- 序列缓存和 `last_ts`/`last_value` 只在事务提交成功后更新，所以 `LatestValue` 看到的值一定已落库。
- 每设备序列数上限 2000（规格第 5 节），超过的新序列丢弃并记日志。
- 设备不存在（已删除）的样本静默丢弃；缓存里的序列 id 失效时自动剔除，下一批重新建立。
- 提交失败（例如磁盘满）时丢弃这一批并记错误日志，不重试，避免内存无限增长。

- [ ] **Step 1: 写失败的测试**

`hub/store/batch_test.go`：

```go
package store

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

func TestAppendFlushAndLatest(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "a")
	st.AppendSamples([]SamplePoint{
		{dev, "cpu.usage", "", t0, 10},
		{dev, "cpu.usage", "", t0 + 1000, 20},
		{dev, "disk.usage", "/data", t0 + 1000, 70},
		{dev, "disk.usage", "/", t0 + 1000, 55},
	})
	if _, ok := st.LatestValue(dev, "cpu.usage", ""); ok {
		t.Fatal("the cache must only change once the batch is committed")
	}
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM samples_raw`); n != 4 {
		t.Fatalf("samples_raw = %d, want 4", n)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM series`); n != 3 {
		t.Fatalf("series = %d, want 3", n)
	}
	if got, ok := st.LatestValue(dev, "cpu.usage", ""); !ok || got != (Latest{"cpu.usage", "", t0 + 1000, 20}) {
		t.Fatalf("LatestValue = %+v, %v", got, ok)
	}
	wantLabels := []Latest{{"disk.usage", "/", t0 + 1000, 55}, {"disk.usage", "/data", t0 + 1000, 70}}
	if got := st.LatestLabels(dev, "disk.usage"); !reflect.DeepEqual(got, wantLabels) {
		t.Fatalf("LatestLabels = %+v", got)
	}
	if got := st.LatestLabels(dev, "net.rx_bps"); len(got) != 0 {
		t.Fatalf("LatestLabels for unknown metric = %+v", got)
	}
	all, err := st.LatestByDevice(ctx, dev)
	if err != nil {
		t.Fatal(err)
	}
	wantAll := append([]Latest{{"cpu.usage", "", t0 + 1000, 20}}, wantLabels...)
	if !reflect.DeepEqual(all, wantAll) {
		t.Fatalf("LatestByDevice = %+v", all)
	}
	if n := queryInt(t, st, `SELECT last_ts FROM series WHERE metric = 'cpu.usage'`); n != t0+1000 {
		t.Fatalf("series.last_ts = %d", n)
	}
}

func TestBatchThresholds(t *testing.T) {
	st, clk := openTest(t)
	dev := mustDevice(t, st, "a")
	mk := func(n int, base int64) []SamplePoint {
		out := make([]SamplePoint, n)
		for i := range out {
			out[i] = SamplePoint{dev, "cpu.usage", "", base + int64(i), float64(i)}
		}
		return out
	}
	// Any Write goes through the writer goroutine, which checks the
	// thresholds first, so it doubles as a synchronisation point.
	sync := func() { mustExec(t, st, `SELECT 1`) }
	count := func() int64 { return queryInt(t, st, `SELECT COUNT(*) FROM samples_raw`) }

	st.AppendSamples(mk(batchMax-1, t0))
	sync()
	if n := count(); n != 0 {
		t.Fatalf("committed %d rows below both thresholds", n)
	}
	clk.Advance(flushInterval)
	sync()
	if n := count(); n != batchMax-1 {
		t.Fatalf("age threshold: %d rows, want %d", n, batchMax-1)
	}
	st.AppendSamples(mk(batchMax, t0+100000))
	sync()
	if n := count(); n != 2*batchMax-1 {
		t.Fatalf("size threshold: %d rows, want %d", n, 2*batchMax-1)
	}
}

func TestCloseFlushesAndCacheReloads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ovp.db")
	clk := clock.NewFake(time.UnixMilli(t0))
	st, err := Open(context.Background(), path, clk)
	if err != nil {
		t.Fatal(err)
	}
	dev := mustDevice(t, st, "a")
	st.AppendSamples([]SamplePoint{{dev, "mem.usage", "", t0, 42}})
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	st, err = Open(context.Background(), path, clk)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if got, ok := st.LatestValue(dev, "mem.usage", ""); !ok || got.Value != 42 || got.TS != t0 {
		t.Fatalf("after reopen LatestValue = %+v, %v", got, ok)
	}
}

func TestSeriesLimitPerDevice(t *testing.T) {
	st, _ := openTest(t)
	dev := mustDevice(t, st, "a")
	pts := make([]SamplePoint, maxSeriesPerDevice+1)
	for i := range pts {
		pts[i] = SamplePoint{dev, "disk.usage", fmt.Sprintf("/mnt/%d", i), t0, 1}
	}
	st.AppendSamples(pts)
	if err := st.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	st.AppendSamples([]SamplePoint{{dev, "disk.usage", "/one-more", t0, 1}})
	if err := st.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM series`); n != maxSeriesPerDevice {
		t.Fatalf("series = %d, want %d", n, maxSeriesPerDevice)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM samples_raw`); n != maxSeriesPerDevice {
		t.Fatalf("samples_raw = %d, want %d", n, maxSeriesPerDevice)
	}
}

func TestSamplesForUnknownDeviceAreDropped(t *testing.T) {
	st, _ := openTest(t)
	st.AppendSamples([]SamplePoint{{999, "cpu.usage", "", t0, 1}})
	if err := st.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM series`) + queryInt(t, st, `SELECT COUNT(*) FROM samples_raw`); n != 0 {
		t.Fatalf("%d rows written for a device that does not exist", n)
	}
}

func TestPausedDropsSamplesButKeepsLastSeen(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "a")
	st.SetSampleWritesPaused(true)
	if !st.SampleWritesPaused() {
		t.Fatal("SampleWritesPaused = false")
	}
	st.AppendSamples([]SamplePoint{{dev, "cpu.usage", "", t0, 1}})
	st.TouchDevice(dev, t0+5000)
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM samples_raw`); n != 0 {
		t.Fatalf("samples_raw = %d while paused", n)
	}
	if n := queryInt(t, st, `SELECT last_seen FROM devices WHERE id = ?`, dev); n != t0+5000 {
		t.Fatalf("last_seen = %d, want %d", n, t0+5000)
	}
	st.SetSampleWritesPaused(false)
	st.AppendSamples([]SamplePoint{{dev, "cpu.usage", "", t0 + 1000, 2}})
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM samples_raw`); n != 1 {
		t.Fatalf("samples_raw = %d after resume, want 1", n)
	}
}

func TestTouchDeviceKeepsMaximum(t *testing.T) {
	st, _ := openTest(t)
	dev := mustDevice(t, st, "a")
	st.TouchDevice(dev, t0+200)
	st.TouchDevice(dev, t0+100)
	if err := st.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	st.TouchDevice(dev, t0+50)
	if err := st.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := queryInt(t, st, `SELECT last_seen FROM devices WHERE id = ?`, dev); n != t0+200 {
		t.Fatalf("last_seen = %d, want %d", n, t0+200)
	}
}

func TestOlderSampleDoesNotRegressLatest(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "a")
	st.AppendSamples([]SamplePoint{{dev, "cpu.usage", "", t0 + 60000, 80}})
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	// A backfilled report arrives later with an older timestamp.
	st.AppendSamples([]SamplePoint{{dev, "cpu.usage", "", t0, 5}})
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.LatestValue(dev, "cpu.usage", ""); got.TS != t0+60000 || got.Value != 80 {
		t.Fatalf("LatestValue = %+v", got)
	}
	var ts int64
	var v float64
	if err := st.Reader().QueryRow(`SELECT last_ts, last_value FROM series`).Scan(&ts, &v); err != nil {
		t.Fatal(err)
	}
	if ts != t0+60000 || v != 80 {
		t.Fatalf("series row = %d, %v", ts, v)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM samples_raw`); n != 2 {
		t.Fatalf("samples_raw = %d, want 2 (the old sample is still stored)", n)
	}
}

func TestStaleCacheHealsAfterDeviceDeletion(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "a")
	st.AppendSamples([]SamplePoint{{dev, "cpu.usage", "", t0, 1}})
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	// Deleted behind the cache's back; ForgetDevice is deliberately not called.
	mustExec(t, st, `DELETE FROM devices WHERE id = ?`, dev)
	st.AppendSamples([]SamplePoint{{dev, "cpu.usage", "", t0 + 1000, 2}})
	if err := st.Flush(ctx); err != nil {
		t.Fatalf("flush with a stale series id must not fail: %v", err)
	}
	if _, ok := st.LatestValue(dev, "cpu.usage", ""); ok {
		t.Fatal("stale cache entry was not evicted")
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM samples_raw`); n != 0 {
		t.Fatalf("samples_raw = %d, want 0", n)
	}
	// The same id comes back (SQLite reuses the highest rowid).
	mustExec(t, st, `INSERT INTO devices(id, name, token_hash, created_at) VALUES(?, 'b', 'hash-b', ?)`, dev, t0)
	st.AppendSamples([]SamplePoint{{dev, "cpu.usage", "", t0 + 2000, 3}})
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if got, ok := st.LatestValue(dev, "cpu.usage", ""); !ok || got.Value != 3 {
		t.Fatalf("LatestValue after re-create = %+v, %v", got, ok)
	}
}

func TestForgetDevice(t *testing.T) {
	st, _ := openTest(t)
	dev := mustDevice(t, st, "a")
	st.AppendSamples([]SamplePoint{{dev, "cpu.usage", "", t0, 1}})
	if err := st.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	st.ForgetDevice(dev)
	if _, ok := st.LatestValue(dev, "cpu.usage", ""); ok {
		t.Fatal("ForgetDevice left the cache entry in place")
	}
}

func TestTakeRawDirtyMin(t *testing.T) {
	st, _ := openTest(t)
	dev := mustDevice(t, st, "a")
	if _, ok := st.TakeRawDirtyMin(); ok {
		t.Fatal("nothing written yet")
	}
	st.AppendSamples([]SamplePoint{{dev, "cpu.usage", "", t0 + 5000, 1}, {dev, "cpu.usage", "", t0 + 1000, 2}})
	if err := st.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if ts, ok := st.TakeRawDirtyMin(); !ok || ts != t0+1000 {
		t.Fatalf("TakeRawDirtyMin = %d, %v", ts, ok)
	}
	if _, ok := st.TakeRawDirtyMin(); ok {
		t.Fatal("the mark must reset after it is taken")
	}
}
```

- [ ] **Step 2: 运行测试，确认失败**

Run: `go test ./hub/store/ -run 'TestAppend|TestBatch|TestClose|TestSeries|TestSamples|TestPaused|TestTouch|TestOlder|TestStale|TestForget|TestTake'`
Expected: 编译失败，输出包含 `undefined: SamplePoint`。

- [ ] **Step 3: 用下面的内容整个替换 `hub/store/batch.go`**

```go
package store

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"sync"
	"time"
)

const (
	pendingMax         = 200000 // cap of each in-memory buffer
	maxSeriesPerDevice = 2000
)

type SamplePoint struct {
	DeviceID int64
	Metric   string
	Label    string
	TS       int64 // Unix milliseconds
	Value    float64
}

type Latest struct {
	Metric, Label string
	TS            int64
	Value         float64
}

type seriesKey struct{ metric, label string }

type seriesEntry struct {
	id    int64
	ts    int64
	value float64
}

type probeRow struct {
	deviceID, probeID, ts int64
	ok                    bool
	latencyMS             uint32
	detail                string
}

// batch buffers samples, probe results and last-seen updates between commits
// and owns the in-memory series cache.
type batch struct {
	mu        sync.Mutex
	samples   []SamplePoint
	probes    []probeRow
	touch     map[int64]int64 // device id -> newest last_seen
	paused    bool
	overflow  uint64 // points dropped because a buffer was full
	dirtyMin  int64  // smallest raw timestamp committed since TakeRawDirtyMin; 0 = none
	lastFlush time.Time

	cmu   sync.RWMutex
	cache map[int64]map[seriesKey]*seriesEntry // device id -> series
}

func (s *Store) initBatch(ctx context.Context) error {
	b := &s.b
	b.touch = make(map[int64]int64)
	b.cache = make(map[int64]map[seriesKey]*seriesEntry)
	b.lastFlush = s.clk.Now()
	rows, err := s.r.QueryContext(ctx, `SELECT id, device_id, metric, label, last_ts, last_value FROM series`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var dev int64
		var k seriesKey
		e := &seriesEntry{}
		if err := rows.Scan(&e.id, &dev, &k.metric, &k.label, &e.ts, &e.value); err != nil {
			return err
		}
		if b.cache[dev] == nil {
			b.cache[dev] = make(map[seriesKey]*seriesEntry)
		}
		b.cache[dev][k] = e
	}
	return rows.Err()
}

// AppendSamples queues points for the next batch commit.
func (s *Store) AppendSamples(points []SamplePoint) {
	if len(points) == 0 {
		return
	}
	b := &s.b
	b.mu.Lock()
	if len(b.samples)+len(points) > pendingMax {
		b.overflow += uint64(len(points))
		b.mu.Unlock()
		return
	}
	b.samples = append(b.samples, points...)
	full := len(b.samples) >= batchMax
	b.mu.Unlock()
	if full {
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
}

// TouchDevice records that a device was seen; it is written with the next batch.
func (s *Store) TouchDevice(id int64, tsMS int64) {
	b := &s.b
	b.mu.Lock()
	if tsMS > b.touch[id] {
		b.touch[id] = tsMS
	}
	b.mu.Unlock()
}

// Flush commits everything that is buffered right now.
func (s *Store) Flush(ctx context.Context) error {
	return s.submit(ctx, writeOp{flush: true})
}

// SetSampleWritesPaused is the disk guard switch: while paused, sample and
// probe-result batches are discarded but last_seen keeps being updated.
func (s *Store) SetSampleWritesPaused(paused bool) {
	s.b.mu.Lock()
	s.b.paused = paused
	s.b.mu.Unlock()
}

func (s *Store) SampleWritesPaused() bool {
	s.b.mu.Lock()
	defer s.b.mu.Unlock()
	return s.b.paused
}

// TakeRawDirtyMin returns the smallest sample timestamp committed to
// samples_raw since the previous call and resets the mark.
func (s *Store) TakeRawDirtyMin() (tsMS int64, ok bool) {
	s.b.mu.Lock()
	defer s.b.mu.Unlock()
	tsMS, s.b.dirtyMin = s.b.dirtyMin, 0
	return tsMS, tsMS != 0
}

// ForgetDevice drops the cached series of a device. Code that deletes a
// device calls it after the delete has been committed.
func (s *Store) ForgetDevice(deviceID int64) {
	s.b.cmu.Lock()
	delete(s.b.cache, deviceID)
	s.b.cmu.Unlock()
}

// LatestValue reads the newest committed value of one series from memory.
func (s *Store) LatestValue(deviceID int64, metric, label string) (Latest, bool) {
	s.b.cmu.RLock()
	defer s.b.cmu.RUnlock()
	e := s.b.cache[deviceID][seriesKey{metric, label}]
	if e == nil || e.ts == 0 {
		return Latest{}, false
	}
	return Latest{Metric: metric, Label: label, TS: e.ts, Value: e.value}, true
}

// LatestLabels reads the newest committed value of every label of a metric.
func (s *Store) LatestLabels(deviceID int64, metric string) []Latest {
	s.b.cmu.RLock()
	var out []Latest
	for k, e := range s.b.cache[deviceID] {
		if k.metric == metric && e.ts != 0 {
			out = append(out, Latest{Metric: metric, Label: k.label, TS: e.ts, Value: e.value})
		}
	}
	s.b.cmu.RUnlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Label < out[j].Label })
	return out
}

// LatestByDevice reads the newest value of every series of a device from the database.
func (s *Store) LatestByDevice(ctx context.Context, deviceID int64) ([]Latest, error) {
	rows, err := s.r.QueryContext(ctx,
		`SELECT metric, label, last_ts, last_value FROM series WHERE device_id = ? AND last_ts > 0 ORDER BY metric, label`, deviceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Latest
	for rows.Next() {
		var l Latest
		if err := rows.Scan(&l.Metric, &l.Label, &l.TS, &l.Value); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

type cacheUpdate struct {
	dev   int64
	key   seriesKey
	id    int64
	ts    int64
	value float64
}

type commitResult struct {
	updates   []cacheUpdate
	evict     []cacheUpdate // only dev and key are set
	minTS     int64
	overLimit int
}

// flush commits the buffered rows in one transaction. Without force it only
// does so when 5000 samples are waiting or one second has passed since the
// last commit. It runs on the writer goroutine.
func (s *Store) flush(force bool) error {
	b := &s.b
	now := s.clk.Now()
	b.mu.Lock()
	pending := len(b.samples) + len(b.probes) + len(b.touch)
	due := force || len(b.samples) >= batchMax || now.Sub(b.lastFlush) >= flushInterval
	if pending == 0 || !due {
		b.mu.Unlock()
		return nil
	}
	samples, probes, touch := b.samples, b.probes, b.touch
	b.samples, b.probes, b.touch = nil, nil, make(map[int64]int64)
	paused, overflow := b.paused, b.overflow
	b.overflow = 0
	b.lastFlush = now
	b.mu.Unlock()

	if overflow > 0 {
		s.log.Warn("store: write buffer full, points dropped", "count", overflow)
	}
	if paused {
		samples, probes = nil, nil
	}

	var res commitResult
	err := s.runTx(context.Background(), func(tx *sql.Tx) error {
		res = commitResult{}
		if err := commitTouch(tx, touch); err != nil {
			return err
		}
		if err := s.commitSamples(tx, samples, &res); err != nil {
			return err
		}
		return commitProbes(tx, probes)
	})
	if err != nil {
		s.log.Error("store: batch commit failed, batch dropped", "err", err,
			"samples", len(samples), "probe_results", len(probes))
		return err
	}
	s.applyCommit(res)
	return nil
}

func commitTouch(tx *sql.Tx, touch map[int64]int64) error {
	if len(touch) == 0 {
		return nil
	}
	stmt, err := tx.Prepare(`UPDATE devices SET last_seen = MAX(last_seen, ?) WHERE id = ?`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for id, ts := range touch {
		if _, err := stmt.Exec(ts, id); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) commitSamples(tx *sql.Tx, pts []SamplePoint, res *commitResult) error {
	if len(pts) == 0 {
		return nil
	}
	type devKey struct {
		dev int64
		key seriesKey
	}
	type agg struct {
		id    int64 // 0 = series not created yet
		ts    int64 // newest timestamp in this batch
		value float64
		skip  bool
	}
	aggs := make(map[devKey]*agg)
	var order []devKey
	added := make(map[int64]int)

	// Pass 1: resolve each distinct series and find its newest point.
	s.b.cmu.RLock()
	for i := range pts {
		p := &pts[i]
		k := devKey{p.DeviceID, seriesKey{p.Metric, p.Label}}
		a := aggs[k]
		if a != nil {
			if p.TS >= a.ts {
				a.ts, a.value = p.TS, p.Value
			}
			continue
		}
		a = &agg{ts: p.TS, value: p.Value}
		if e := s.b.cache[p.DeviceID][k.key]; e != nil {
			a.id = e.id
		} else if len(s.b.cache[p.DeviceID])+added[p.DeviceID] >= maxSeriesPerDevice {
			a.skip = true
			res.overLimit++
		} else {
			added[p.DeviceID]++
		}
		aggs[k] = a
		order = append(order, k)
	}
	s.b.cmu.RUnlock()

	// Pass 2: create missing series and move last_ts/last_value forward.
	upd, err := tx.Prepare(`UPDATE series SET
		last_value = CASE WHEN ?1 >= last_ts THEN ?2 ELSE last_value END,
		last_ts = MAX(last_ts, ?1) WHERE id = ?3`)
	if err != nil {
		return err
	}
	defer upd.Close()
	for _, k := range order {
		a := aggs[k]
		if a.skip {
			continue
		}
		if a.id == 0 {
			// The WHERE EXISTS guard keeps samples of deleted devices from
			// failing the whole batch on the foreign key.
			if _, err := tx.Exec(`INSERT INTO series(device_id, metric, label)
				SELECT ?1, ?2, ?3 WHERE EXISTS (SELECT 1 FROM devices WHERE id = ?1)
				ON CONFLICT(device_id, metric, label) DO NOTHING`, k.dev, k.key.metric, k.key.label); err != nil {
				return err
			}
			err := tx.QueryRow(`SELECT id FROM series WHERE device_id = ? AND metric = ? AND label = ?`,
				k.dev, k.key.metric, k.key.label).Scan(&a.id)
			if errors.Is(err, sql.ErrNoRows) {
				a.skip = true
				continue
			}
			if err != nil {
				return err
			}
		}
		r, err := upd.Exec(a.ts, a.value, a.id)
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n == 0 {
			// The cached series id no longer exists (its device was deleted).
			a.skip = true
			res.evict = append(res.evict, cacheUpdate{dev: k.dev, key: k.key})
			continue
		}
		res.updates = append(res.updates, cacheUpdate{dev: k.dev, key: k.key, id: a.id, ts: a.ts, value: a.value})
	}

	// Pass 3: insert the points.
	ins, err := tx.Prepare(`INSERT OR REPLACE INTO samples_raw(series_id, ts, value) VALUES(?, ?, ?)`)
	if err != nil {
		return err
	}
	defer ins.Close()
	for i := range pts {
		p := &pts[i]
		a := aggs[devKey{p.DeviceID, seriesKey{p.Metric, p.Label}}]
		if a.skip {
			continue
		}
		if _, err := ins.Exec(a.id, p.TS, p.Value); err != nil {
			return err
		}
		if res.minTS == 0 || p.TS < res.minTS {
			res.minTS = p.TS
		}
	}
	return nil
}

func commitProbes(tx *sql.Tx, rows []probeRow) error {
	if len(rows) == 0 {
		return nil
	}
	// Both statements check that the probe belongs to the reporting device.
	ins, err := tx.Prepare(`INSERT OR REPLACE INTO probe_results_raw(probe_id, ts, ok, latency_ms, detail)
		SELECT ?1, ?2, ?3, ?4, ?5 WHERE EXISTS (SELECT 1 FROM probes WHERE id = ?1 AND device_id = ?6)`)
	if err != nil {
		return err
	}
	defer ins.Close()
	upd, err := tx.Prepare(`UPDATE probes SET last_ok = ?1, last_checked_at = ?2
		WHERE id = ?3 AND device_id = ?4 AND last_checked_at <= ?2`)
	if err != nil {
		return err
	}
	defer upd.Close()
	for _, r := range rows {
		if _, err := ins.Exec(r.probeID, r.ts, r.ok, int64(r.latencyMS), r.detail, r.deviceID); err != nil {
			return err
		}
		if _, err := upd.Exec(r.ok, r.ts, r.probeID, r.deviceID); err != nil {
			return err
		}
	}
	return nil
}

// applyCommit publishes a committed batch to the in-memory cache.
func (s *Store) applyCommit(res commitResult) {
	b := &s.b
	b.cmu.Lock()
	for _, u := range res.evict {
		delete(b.cache[u.dev], u.key)
	}
	for _, u := range res.updates {
		m := b.cache[u.dev]
		if m == nil {
			m = make(map[seriesKey]*seriesEntry)
			b.cache[u.dev] = m
		}
		e := m[u.key]
		if e == nil {
			e = &seriesEntry{}
			m[u.key] = e
		}
		e.id = u.id
		if u.ts >= e.ts {
			e.ts, e.value = u.ts, u.value
		}
	}
	b.cmu.Unlock()

	if res.overLimit > 0 {
		s.log.Warn("store: per-device series limit reached, new series dropped",
			"limit", maxSeriesPerDevice, "series", res.overLimit)
	}
	if res.minTS != 0 {
		b.mu.Lock()
		if b.dirtyMin == 0 || res.minTS < b.dirtyMin {
			b.dirtyMin = res.minTS
		}
		b.mu.Unlock()
	}
}
```

- [ ] **Step 4: 运行测试，确认通过**

Run: `go test ./hub/store/`
Expected: `ok  	github.com/tsix2019/omniviewplus/hub/store`

- [ ] **Step 5: 提交**

```bash
git add hub/store
git commit -m "feat(hub): batch sample writes and keep an in-memory series cache"
```

---

### Task 6: 探测定义读取与探测结果写入（`hub/store/probes.go`）

**Files:**
- Create: `hub/store/probes.go`
- Test: `hub/store/probes_test.go`

**Interfaces:**
- Consumes（Task 3、5）：`s.r *sql.DB`；`s.b.mu sync.Mutex` 保护的 `s.b.probes []probeRow` 和 `s.b.overflow uint64`；`type probeRow struct { deviceID, probeID, ts int64; ok bool; latencyMS uint32; detail string }`；常量 `pendingMax`；`(*Store).Flush(ctx) error`（提交时只写属于该设备的探测，并更新 `probes.last_ok`、`last_checked_at`）。测试辅助 `openTest`、`mustExec`、`queryInt`、`mustDevice`、`t0`。`ovpv1.ProbeResult` 字段 `ProbeId int64`、`CheckedAtMs int64`、`Ok bool`、`LatencyMs uint32`、`Detail string`。
- Produces（前三项是规格第 19 节的签名）：

```go
type Probe struct {
    ID, DeviceID            int64
    Name, Kind, Target      string
    IntervalSec, TimeoutSec int
    Expect                  string
    ExpectStatus            int
    Severity                string
    Enabled                 bool
    LastOK                  *bool
    LastCheckedAt           int64
}
func (s *Store) ListProbes(ctx context.Context, deviceID int64) ([]Probe, error)   // deviceID=0 表示全部；按 id 升序
func (s *Store) AppendProbeResults(deviceID int64, rs []*ovpv1.ProbeResult, recvMS int64, ageMS uint32)  // 异步入队

// 新增：把 rs 中每条结果的 CheckedAtMs 就地改写为服务端时间（与 AppendProbeResults 入库用的时间一致）。
func NormalizeProbeTimes(rs []*ovpv1.ProbeResult, recvMS int64, ageMS uint32)
```

入库时间的算法（规格没有规定，见「规格澄清」第 5 条）：同一个 `Report` 里最晚的一条结果记为 `recvMS − ageMS`，其余按各自 `checked_at_ms` 与最晚一条的差值往前推（差值上限 1 小时）。只使用采集端时钟的**差值**，不依赖它的绝对值。对已经规范化过的结果再算一次得到相同的值。

- [ ] **Step 1: 写失败的测试**

`hub/store/probes_test.go`：

```go
package store

import (
	"context"
	"testing"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

func addProbe(t *testing.T, st *Store, dev int64, name string, enabled bool) int64 {
	t.Helper()
	mustExec(t, st, `INSERT INTO probes(device_id, name, kind, target, interval_sec, timeout_sec, expect,
		expect_status, severity, enabled, created_at)
		VALUES(?, ?, 'http', 'http://localhost/', 30, 5, 'ok', 204, 'critical', ?, ?)`, dev, name, enabled, t0)
	return queryInt(t, st, `SELECT id FROM probes WHERE name = ?`, name)
}

func TestListProbes(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	a, b := mustDevice(t, st, "a"), mustDevice(t, st, "b")
	p1 := addProbe(t, st, a, "p1", true)
	addProbe(t, st, a, "p2", false)
	addProbe(t, st, b, "p3", true)

	all, err := st.ListProbes(ctx, 0)
	if err != nil || len(all) != 3 {
		t.Fatalf("ListProbes(0) = %d probes, %v", len(all), err)
	}
	mine, err := st.ListProbes(ctx, a)
	if err != nil || len(mine) != 2 {
		t.Fatalf("ListProbes(a) = %d probes, %v", len(mine), err)
	}
	want := Probe{ID: p1, DeviceID: a, Name: "p1", Kind: "http", Target: "http://localhost/",
		IntervalSec: 30, TimeoutSec: 5, Expect: "ok", ExpectStatus: 204, Severity: "critical", Enabled: true}
	if mine[0] != want {
		t.Fatalf("probe = %+v, want %+v", mine[0], want)
	}
	if mine[1].Enabled {
		t.Fatal("p2 must be disabled")
	}
}

func TestAppendProbeResults(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	a, b := mustDevice(t, st, "a"), mustDevice(t, st, "b")
	p1 := addProbe(t, st, a, "p1", true)
	p2 := addProbe(t, st, b, "p2", true)

	recv := t0 + 100000
	st.AppendProbeResults(a, []*ovpv1.ProbeResult{
		{ProbeId: p1, CheckedAtMs: 1000, Ok: false, Detail: "timeout"},
		{ProbeId: p1, CheckedAtMs: 11000, Ok: true, LatencyMs: 12},
		{ProbeId: p2, CheckedAtMs: 11000, Ok: true, LatencyMs: 1}, // not a's probe
	}, recv, 5000)
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}

	if n := queryInt(t, st, `SELECT COUNT(*) FROM probe_results_raw WHERE probe_id = ?`, p2); n != 0 {
		t.Fatal("a device must not be able to write results for another device's probe")
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM probe_results_raw WHERE probe_id = ?`, p1); n != 2 {
		t.Fatalf("results for p1 = %d, want 2", n)
	}
	// The newest result lands at recv-age; the older one keeps its 10 s distance.
	if n := queryInt(t, st, `SELECT ok FROM probe_results_raw WHERE probe_id = ? AND ts = ?`, p1, t0+95000); n != 1 {
		t.Fatal("newest result missing at recv-age")
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM probe_results_raw WHERE probe_id = ? AND ts = ? AND ok = 0 AND detail = 'timeout'`, p1, t0+85000); n != 1 {
		t.Fatal("older result missing 10 s earlier")
	}

	probes, _ := st.ListProbes(ctx, 0)
	if probes[0].LastOK == nil || !*probes[0].LastOK || probes[0].LastCheckedAt != t0+95000 {
		t.Fatalf("p1 state = %+v", probes[0])
	}
	if probes[1].LastOK != nil || probes[1].LastCheckedAt != 0 {
		t.Fatalf("p2 state must be untouched: %+v", probes[1])
	}
}

func TestNormalizeProbeTimesIsIdempotent(t *testing.T) {
	rs := []*ovpv1.ProbeResult{{ProbeId: 1, CheckedAtMs: 1000}, {ProbeId: 1, CheckedAtMs: 11000}}
	for round := 0; round < 2; round++ {
		NormalizeProbeTimes(rs, t0+100000, 5000)
		if rs[0].CheckedAtMs != t0+85000 || rs[1].CheckedAtMs != t0+95000 {
			t.Fatalf("round %d: got %d, %d", round, rs[0].CheckedAtMs, rs[1].CheckedAtMs)
		}
	}
	NormalizeProbeTimes(nil, t0, 0) // must not panic
}
```

- [ ] **Step 2: 运行测试，确认失败**

Run: `go test ./hub/store/ -run 'Probe'`
Expected: 编译失败，输出包含 `undefined: Probe`。

- [ ] **Step 3: 实现 `hub/store/probes.go`**

```go
package store

import (
	"context"
	"database/sql"
	"math"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

type Probe struct {
	ID, DeviceID            int64
	Name, Kind, Target      string
	IntervalSec, TimeoutSec int
	Expect                  string
	ExpectStatus            int
	Severity                string
	Enabled                 bool
	LastOK                  *bool
	LastCheckedAt           int64
}

// ListProbes returns the probes of one device, or of all devices when deviceID is 0.
func (s *Store) ListProbes(ctx context.Context, deviceID int64) ([]Probe, error) {
	q := `SELECT id, device_id, name, kind, target, interval_sec, timeout_sec, expect, expect_status,
		severity, enabled, last_ok, last_checked_at FROM probes`
	var args []any
	if deviceID != 0 {
		q += ` WHERE device_id = ?`
		args = append(args, deviceID)
	}
	q += ` ORDER BY id`
	rows, err := s.r.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Probe
	for rows.Next() {
		var p Probe
		var lastOK sql.NullBool
		if err := rows.Scan(&p.ID, &p.DeviceID, &p.Name, &p.Kind, &p.Target, &p.IntervalSec, &p.TimeoutSec,
			&p.Expect, &p.ExpectStatus, &p.Severity, &p.Enabled, &lastOK, &p.LastCheckedAt); err != nil {
			return nil, err
		}
		if lastOK.Valid {
			v := lastOK.Bool
			p.LastOK = &v
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// maxProbeSpreadMS bounds how far apart two results of one report may be placed.
const maxProbeSpreadMS = 3_600_000

// probeTimes maps the results of one report to hub time: the newest result
// is placed at recvMS-ageMS and the others keep their distance to it. Only
// differences of the agent clock are used, never its absolute value.
func probeTimes(rs []*ovpv1.ProbeResult, recvMS int64, ageMS uint32) []int64 {
	base := recvMS - int64(ageMS)
	newest := int64(math.MinInt64)
	for _, r := range rs {
		if c := r.GetCheckedAtMs(); c > newest {
			newest = c
		}
	}
	out := make([]int64, len(rs))
	for i, r := range rs {
		off := int64(maxProbeSpreadMS)
		if d := newest - r.GetCheckedAtMs(); d >= 0 && d < maxProbeSpreadMS {
			off = d
		}
		out[i] = base - off
	}
	return out
}

// NormalizeProbeTimes rewrites CheckedAtMs of every result to hub time, the
// same value AppendProbeResults stores. Applying it twice changes nothing.
func NormalizeProbeTimes(rs []*ovpv1.ProbeResult, recvMS int64, ageMS uint32) {
	for i, ts := range probeTimes(rs, recvMS, ageMS) {
		rs[i].CheckedAtMs = ts
	}
}

// AppendProbeResults queues the probe results of one report for the next
// batch commit. Results for probes that do not belong to deviceID are
// discarded at commit time.
func (s *Store) AppendProbeResults(deviceID int64, rs []*ovpv1.ProbeResult, recvMS int64, ageMS uint32) {
	if len(rs) == 0 {
		return
	}
	ts := probeTimes(rs, recvMS, ageMS)
	rows := make([]probeRow, len(rs))
	for i, r := range rs {
		rows[i] = probeRow{
			deviceID: deviceID, probeID: r.GetProbeId(), ts: ts[i],
			ok: r.GetOk(), latencyMS: r.GetLatencyMs(), detail: r.GetDetail(),
		}
	}
	b := &s.b
	b.mu.Lock()
	if len(b.probes)+len(rows) > pendingMax {
		b.overflow += uint64(len(rows))
	} else {
		b.probes = append(b.probes, rows...)
	}
	b.mu.Unlock()
}
```

- [ ] **Step 4: 运行测试，确认通过**

Run: `go test ./hub/store/`
Expected: `ok  	github.com/tsix2019/omniviewplus/hub/store`

- [ ] **Step 5: 提交**

```bash
git add hub/store
git commit -m "feat(hub): read probe definitions and store probe results"
```

---

### Task 7: 历史查询 `QueryRange`（`hub/store/query.go`）

**Files:**
- Create: `hub/store/query.go`
- Test: `hub/store/query_test.go`

**Interfaces:**
- Consumes（Task 3）：`s.r *sql.DB`、`(*Store).Write`；测试辅助 `openTest`、`mustExec`、`mustDevice`、`t0`。
- Produces（规格第 19 节的签名）：

```go
type Point struct{ TS int64; Avg, Max float64 }
type SeriesData struct{ DeviceID int64; Metric, Label string; Points []Point }
// label 为 nil 表示该指标的全部标签；非 nil 时精确匹配（空串是合法标签）。
// 结果按 device_id、metric、label 排序；范围内没有数据的序列也会返回，Points 为空切片。
// deviceIDs 或 metrics 为空、或 toMS < fromMS 时返回 nil, nil。
func (s *Store) QueryRange(ctx context.Context, deviceIDs []int64, metrics []string, label *string, fromMS, toMS int64) ([]SeriesData, error)

// 包内常量（Task 8 也使用）
const ( minuteMS = 60_000; hourMS = 3_600_000 )
```

范围到表的映射（规格 8.5）：`toMS − fromMS` ≤ 2 小时读 `samples_raw`（原样返回，`Avg == Max == value`）；≤ 48 小时读 `samples_1m`，最多 1440 点；更大读 `samples_1h`，最多 1000 点。超出上限时把相邻的 k 个桶合并（`Avg` 按 `n` 加权，`Max` 取最大，`TS` 取合并后桶的起点），k 是使点数不超过上限的最小整数。聚合表的下界取 `fromMS` 所在桶的起点，这样查询起点落在桶中间时不会丢掉第一个桶。

- [ ] **Step 1: 写失败的测试**

`hub/store/query_test.go`：

```go
package store

import (
	"context"
	"database/sql"
	"reflect"
	"testing"
)

func seedSeries(t *testing.T, st *Store, id, dev int64, metric, label string) {
	t.Helper()
	mustExec(t, st, `INSERT INTO series(id, device_id, metric, label, last_ts) VALUES(?, ?, ?, ?, ?)`, id, dev, metric, label, t0)
}

func TestQueryRangePicksTableBySpan(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "a")
	seedSeries(t, st, 1, dev, "cpu.usage", "")
	mustExec(t, st, `INSERT INTO samples_raw(series_id, ts, value) VALUES(1, ?, 11)`, t0+1000)
	mustExec(t, st, `INSERT INTO samples_1m(series_id, ts, avg, max, n) VALUES(1, ?, 22, 23, 2)`, t0)
	mustExec(t, st, `INSERT INTO samples_1h(series_id, ts, avg, max, n) VALUES(1, ?, 33, 34, 60)`, t0)

	cases := []struct {
		name string
		span int64
		want Point
	}{
		{"1h reads raw", hourMS, Point{t0 + 1000, 11, 11}},
		{"exactly 2h reads raw", 2 * hourMS, Point{t0 + 1000, 11, 11}},
		{"just over 2h reads 1m", 2*hourMS + 1, Point{t0, 22, 23}},
		{"exactly 48h reads 1m", 48 * hourMS, Point{t0, 22, 23}},
		{"just over 48h reads 1h", 48*hourMS + 1, Point{t0, 33, 34}},
	}
	for _, c := range cases {
		got, err := st.QueryRange(ctx, []int64{dev}, []string{"cpu.usage"}, nil, t0, t0+c.span)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if len(got) != 1 || len(got[0].Points) != 1 || got[0].Points[0] != c.want {
			t.Errorf("%s: got %+v", c.name, got)
		}
	}

	// A range that starts in the middle of a bucket still includes that bucket.
	got, _ := st.QueryRange(ctx, []int64{dev}, []string{"cpu.usage"}, nil, t0+30000, t0+30000+6*hourMS)
	if len(got) != 1 || len(got[0].Points) != 1 {
		t.Errorf("mid-bucket start lost the first bucket: %+v", got)
	}
}

func TestQueryRangeFiltersAndOrder(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	d1, d2 := mustDevice(t, st, "a"), mustDevice(t, st, "b")
	seedSeries(t, st, 1, d1, "cpu.usage", "")
	seedSeries(t, st, 2, d1, "disk.usage", "/data")
	seedSeries(t, st, 3, d1, "disk.usage", "/")
	seedSeries(t, st, 4, d2, "cpu.usage", "")
	for id := 1; id <= 3; id++ {
		mustExec(t, st, `INSERT INTO samples_raw(series_id, ts, value) VALUES(?, ?, ?)`, id, t0+1000, float64(id))
	}
	from, to := t0, t0+hourMS

	got, err := st.QueryRange(ctx, []int64{d1}, []string{"disk.usage"}, nil, from, to)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Label != "/" || got[1].Label != "/data" || got[0].DeviceID != d1 || got[0].Metric != "disk.usage" {
		t.Fatalf("all labels: %+v", got)
	}

	root := "/"
	got, _ = st.QueryRange(ctx, []int64{d1}, []string{"disk.usage"}, &root, from, to)
	if len(got) != 1 || !reflect.DeepEqual(got[0].Points, []Point{{t0 + 1000, 3, 3}}) {
		t.Fatalf("label filter: %+v", got)
	}

	empty := ""
	got, _ = st.QueryRange(ctx, []int64{d1}, []string{"cpu.usage", "disk.usage"}, &empty, from, to)
	if len(got) != 1 || got[0].Metric != "cpu.usage" {
		t.Fatalf("empty-string label must match exactly: %+v", got)
	}

	got, _ = st.QueryRange(ctx, []int64{d2, d1}, []string{"cpu.usage"}, nil, from, to)
	if len(got) != 2 || got[0].DeviceID != d1 || got[1].DeviceID != d2 {
		t.Fatalf("multi-device order: %+v", got)
	}
	if got[1].Points == nil || len(got[1].Points) != 0 {
		t.Fatalf("a series without data in range must come back with an empty, non-nil Points: %#v", got[1].Points)
	}

	if got, _ := st.QueryRange(ctx, []int64{d1}, []string{"nope"}, nil, from, to); len(got) != 0 {
		t.Fatalf("unknown metric: %+v", got)
	}
	if got, err := st.QueryRange(ctx, nil, []string{"cpu.usage"}, nil, from, to); got != nil || err != nil {
		t.Fatalf("no devices: %+v, %v", got, err)
	}
	if got, err := st.QueryRange(ctx, []int64{d1}, []string{"cpu.usage"}, nil, to, from); got != nil || err != nil {
		t.Fatalf("inverted range: %+v, %v", got, err)
	}
}

func bulkAgg(t *testing.T, st *Store, table string, rows int, stepMS int64) {
	t.Helper()
	err := st.Write(context.Background(), func(tx *sql.Tx) error {
		for i := 0; i < rows; i++ {
			n := 1
			if i%2 == 1 {
				n = 3
			}
			if _, err := tx.Exec(`INSERT INTO `+table+`(series_id, ts, avg, max, n) VALUES(1, ?, ?, ?, ?)`,
				t0+int64(i)*stepMS, float64(i), float64(i)+0.5, n); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestQueryRangeCapsPoints(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "a")
	seedSeries(t, st, 1, dev, "cpu.usage", "")

	// 48 h of 1-minute rows = 2880 rows, capped to 1440 by merging pairs.
	bulkAgg(t, st, "samples_1m", 2880, minuteMS)
	got, err := st.QueryRange(ctx, []int64{dev}, []string{"cpu.usage"}, nil, t0, t0+48*hourMS)
	if err != nil {
		t.Fatal(err)
	}
	pts := got[0].Points
	if len(pts) != 1440 {
		t.Fatalf("1m points = %d, want 1440", len(pts))
	}
	// First merged bucket: (0*1 + 1*3) / 4 = 0.75, max(0.5, 1.5) = 1.5.
	if pts[0] != (Point{t0, 0.75, 1.5}) || pts[1].TS != t0+2*minuteMS {
		t.Fatalf("merged buckets = %+v, %+v", pts[0], pts[1])
	}

	// 1500 hourly rows, capped to at most 1000: pairs again, 750 points.
	bulkAgg(t, st, "samples_1h", 1500, hourMS)
	got, err = st.QueryRange(ctx, []int64{dev}, []string{"cpu.usage"}, nil, t0, t0+1500*hourMS)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(got[0].Points); n != 750 {
		t.Fatalf("1h points = %d, want 750", n)
	}

	// 24 h with both ends inclusive is 1441 rows: one over the cap, so they
	// are merged in pairs into 721 points.
	got, _ = st.QueryRange(ctx, []int64{dev}, []string{"cpu.usage"}, nil, t0, t0+24*hourMS)
	if n := len(got[0].Points); n != 721 {
		t.Fatalf("24h of 1m rows = %d points, want 721", n)
	}

	// Exactly at the cap nothing is merged.
	got, _ = st.QueryRange(ctx, []int64{dev}, []string{"cpu.usage"}, nil, t0, t0+24*hourMS-minuteMS)
	if n := len(got[0].Points); n != 1440 {
		t.Fatalf("1440 rows must come back unmerged, got %d points", n)
	}
}
```

- [ ] **Step 2: 运行测试，确认失败**

Run: `go test ./hub/store/ -run 'TestQueryRange'`
Expected: 编译失败，输出包含 `undefined: Point`。

- [ ] **Step 3: 实现 `hub/store/query.go`**

```go
package store

import (
	"context"
	"strings"
)

type Point struct {
	TS       int64
	Avg, Max float64
}

type SeriesData struct {
	DeviceID      int64
	Metric, Label string
	Points        []Point
}

const (
	minuteMS = 60_000
	hourMS   = 3_600_000

	rawRangeMS  = 2 * hourMS  // ranges up to this read samples_raw
	m1RangeMS   = 48 * hourMS // ranges up to this read samples_1m
	m1MaxPoints = 1440
	h1MaxPoints = 1000
)

func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

// QueryRange returns the history of every series matching the devices,
// metrics and (optional) label, reading the table that fits the range.
func (s *Store) QueryRange(ctx context.Context, deviceIDs []int64, metrics []string, label *string, fromMS, toMS int64) ([]SeriesData, error) {
	if len(deviceIDs) == 0 || len(metrics) == 0 || toMS < fromMS {
		return nil, nil
	}
	args := make([]any, 0, len(deviceIDs)+len(metrics)+1)
	for _, id := range deviceIDs {
		args = append(args, id)
	}
	for _, m := range metrics {
		args = append(args, m)
	}
	q := `SELECT id, device_id, metric, label FROM series WHERE device_id IN (` + placeholders(len(deviceIDs)) +
		`) AND metric IN (` + placeholders(len(metrics)) + `)`
	if label != nil {
		q += ` AND label = ?`
		args = append(args, *label)
	}
	q += ` ORDER BY device_id, metric, label`

	rows, err := s.r.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	var ids []int64
	var out []SeriesData
	for rows.Next() {
		var id int64
		var sd SeriesData
		if err := rows.Scan(&id, &sd.DeviceID, &sd.Metric, &sd.Label); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
		out = append(out, sd)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	span := toMS - fromMS
	for i, id := range ids {
		var pts []Point
		switch {
		case span <= rawRangeMS:
			pts, err = s.rawPoints(ctx, id, fromMS, toMS)
		case span <= m1RangeMS:
			pts, err = s.aggPoints(ctx, "samples_1m", id, fromMS, toMS, minuteMS, m1MaxPoints)
		default:
			pts, err = s.aggPoints(ctx, "samples_1h", id, fromMS, toMS, hourMS, h1MaxPoints)
		}
		if err != nil {
			return nil, err
		}
		out[i].Points = pts
	}
	return out, nil
}

func (s *Store) rawPoints(ctx context.Context, seriesID, fromMS, toMS int64) ([]Point, error) {
	rows, err := s.r.QueryContext(ctx,
		`SELECT ts, value FROM samples_raw WHERE series_id = ? AND ts >= ? AND ts <= ? ORDER BY ts`, seriesID, fromMS, toMS)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Point{}
	for rows.Next() {
		var p Point
		if err := rows.Scan(&p.TS, &p.Avg); err != nil {
			return nil, err
		}
		p.Max = p.Avg
		out = append(out, p)
	}
	return out, rows.Err()
}

type aggRow struct {
	ts       int64
	avg, max float64
	n        int64
}

// aggPoints reads one of the downsampled tables. table is a constant chosen
// by QueryRange, never user input.
func (s *Store) aggPoints(ctx context.Context, table string, seriesID, fromMS, toMS, stepMS int64, maxPoints int) ([]Point, error) {
	lower := fromMS - fromMS%stepMS
	rows, err := s.r.QueryContext(ctx,
		`SELECT ts, avg, max, n FROM `+table+` WHERE series_id = ? AND ts >= ? AND ts <= ? ORDER BY ts`, seriesID, lower, toMS)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var raw []aggRow
	for rows.Next() {
		var r aggRow
		if err := rows.Scan(&r.ts, &r.avg, &r.max, &r.n); err != nil {
			return nil, err
		}
		raw = append(raw, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return rebucket(raw, stepMS, maxPoints), nil
}

// rebucket merges neighbouring buckets until at most maxPoints remain. The
// merged average is weighted by the sample count of each bucket.
func rebucket(rows []aggRow, stepMS int64, maxPoints int) []Point {
	out := make([]Point, 0, min(len(rows), maxPoints))
	if len(rows) <= maxPoints {
		for _, r := range rows {
			out = append(out, Point{TS: r.ts, Avg: r.avg, Max: r.max})
		}
		return out
	}
	first := rows[0].ts
	steps := (rows[len(rows)-1].ts-first)/stepMS + 1
	k := (steps + int64(maxPoints) - 1) / int64(maxPoints)
	width := k * stepMS

	cur := int64(-1)
	var sum, mx float64
	var n int64
	emit := func() {
		if n > 0 {
			out = append(out, Point{TS: first + cur*width, Avg: sum / float64(n), Max: mx})
		}
	}
	for _, r := range rows {
		idx := (r.ts - first) / width
		if idx != cur {
			emit()
			cur, sum, n, mx = idx, 0, 0, r.max
		}
		sum += r.avg * float64(r.n)
		n += r.n
		if r.max > mx {
			mx = r.max
		}
	}
	emit()
	return out
}
```

- [ ] **Step 4: 运行测试，确认通过**

Run: `go test ./hub/store/`
Expected: `ok  	github.com/tsix2019/omniviewplus/hub/store`

- [ ] **Step 5: 提交**

```bash
git add hub/store
git commit -m "feat(hub): add range queries with per-range table selection and point caps"
```

---

### Task 8: 降采样、保留期与管理操作的存储原语（`hub/store`）

**Files:**
- Create: `hub/store/rollup.go`
- Create: `hub/store/retention.go`
- Create: `hub/store/admin.go`
- Test: `hub/store/rollup_test.go`

**Interfaces:**
- Consumes（Task 3、5、7）：`(*Store).Write`、`s.r *sql.DB`、`(*Store).submit(ctx, writeOp{raw: func(db *sql.DB) error}) error`（`raw` 在写协程里、事务之外执行，执行前会先强制提交缓冲）、`(*Store).AppendSamples`、`(*Store).Flush`、常量 `minuteMS`、`hourMS`；测试辅助 `openTest`、`mustExec`、`queryInt`、`mustDevice`、`t0`。
- Produces（全部是新增，供 `hub/maintenance` 和 `ovp-hub doctor` 使用）：

```go
// 三个降采样函数都是幂等的（INSERT OR REPLACE），区间为 [fromMS, toMS)，各自在一个写事务里完成。
func (s *Store) RollupRawTo1m(ctx context.Context, fromMS, toMS int64) error     // samples_raw → samples_1m
func (s *Store) Rollup1mTo1h(ctx context.Context, fromMS, toMS int64) error      // samples_1m → samples_1h，avg 按 n 加权
func (s *Store) RollupProbesTo1h(ctx context.Context, fromMS, toMS int64) error  // probe_results_raw → probe_results_1h

// 删除 ts < cutoffMS 的行，每个事务最多删 batch 行；返回删除总数。
// table 只能是 samples_raw、samples_1m、samples_1h、probe_results_raw、probe_results_1h。
func (s *Store) DeleteSamplesBefore(ctx context.Context, table string, cutoffMS int64, batch int) (int64, error)
func (s *Store) DeleteResolvedAlertsBefore(ctx context.Context, cutoffMS int64, batch int) (int64, error)  // 只删已恢复的告警
func (s *Store) DeleteAuditBefore(ctx context.Context, cutoffMS int64, batch int) (int64, error)

func (s *Store) VacuumInto(ctx context.Context, file string) error        // VACUUM INTO；file 已存在时报错
func (s *Store) IntegrityCheck(ctx context.Context) ([]string, error)     // 返回问题列表；数据库完好时为空
func (s *Store) SchemaVersion(ctx context.Context) (int, error)           // PRAGMA user_version
```

实现要点：样本表的主键是 `(series_id, ts)`，按 `ts` 过滤会全表扫描。所以降采样用 `series`（或 `probes`）表驱动，对每个序列做主键范围查找（`CROSS JOIN` 在 SQLite 中固定连接顺序），并用 `series.last_ts >= fromMS` 跳过这段时间内没有数据的序列；保留期删除同样按序列逐个做主键范围删除。

- [ ] **Step 1: 写失败的测试**

`hub/store/rollup_test.go`：

```go
package store

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

type aggOut struct {
	TS       int64
	Avg, Max float64
	N        int64
}

func readAgg(t *testing.T, st *Store, table string) []aggOut {
	t.Helper()
	rows, err := st.Reader().Query(`SELECT ts, avg, max, n FROM ` + table + ` ORDER BY series_id, ts`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []aggOut
	for rows.Next() {
		var a aggOut
		if err := rows.Scan(&a.TS, &a.Avg, &a.Max, &a.N); err != nil {
			t.Fatal(err)
		}
		out = append(out, a)
	}
	return out
}

func TestRollupRawTo1mIsIdempotent(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "a")
	st.AppendSamples([]SamplePoint{
		{dev, "cpu.usage", "", t0, 10},
		{dev, "cpu.usage", "", t0 + 20000, 20},
		{dev, "cpu.usage", "", t0 + 40000, 60},
		{dev, "cpu.usage", "", t0 + 60000, 100},
		{dev, "cpu.usage", "", t0 + 90000, 50},
		{dev, "cpu.usage", "", t0 + 120000, 1}, // outside the rolled-up range
	})
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	want := []aggOut{{t0, 30, 60, 3}, {t0 + minuteMS, 75, 100, 2}}
	for round := 0; round < 3; round++ {
		if err := st.RollupRawTo1m(ctx, t0, t0+2*minuteMS); err != nil {
			t.Fatal(err)
		}
		if got := readAgg(t, st, "samples_1m"); !reflect.DeepEqual(got, want) {
			t.Fatalf("round %d: samples_1m = %+v", round, got)
		}
	}
}

func TestRollup1mTo1hWeightsByCount(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "a")
	mustExec(t, st, `INSERT INTO series(id, device_id, metric, last_ts) VALUES(1, ?, 'cpu.usage', ?)`, dev, t0+2*hourMS)
	mustExec(t, st, `INSERT INTO samples_1m(series_id, ts, avg, max, n) VALUES(1, ?, 10, 15, 1)`, t0)
	mustExec(t, st, `INSERT INTO samples_1m(series_id, ts, avg, max, n) VALUES(1, ?, 20, 90, 3)`, t0+minuteMS)
	mustExec(t, st, `INSERT INTO samples_1m(series_id, ts, avg, max, n) VALUES(1, ?, 5, 5, 2)`, t0+hourMS)
	want := []aggOut{{t0, 17.5, 90, 4}, {t0 + hourMS, 5, 5, 2}}
	for round := 0; round < 2; round++ {
		if err := st.Rollup1mTo1h(ctx, t0, t0+2*hourMS); err != nil {
			t.Fatal(err)
		}
		if got := readAgg(t, st, "samples_1h"); !reflect.DeepEqual(got, want) {
			t.Fatalf("round %d: samples_1h = %+v", round, got)
		}
	}
}

func TestRollupProbesTo1h(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "a")
	mustExec(t, st, `INSERT INTO probes(id, device_id, name, kind, target, created_at) VALUES(1, ?, 'web', 'tcp', 'localhost:80', 0)`, dev)
	mustExec(t, st, `INSERT INTO probe_results_raw(probe_id, ts, ok, latency_ms, detail) VALUES(1, ?, 1, 10, '')`, t0+1000)
	mustExec(t, st, `INSERT INTO probe_results_raw(probe_id, ts, ok, latency_ms, detail) VALUES(1, ?, 0, 0, 'refused')`, t0+2000)
	mustExec(t, st, `INSERT INTO probe_results_raw(probe_id, ts, ok, latency_ms, detail) VALUES(1, ?, 1, 20, '')`, t0+3000)
	for round := 0; round < 2; round++ {
		if err := st.RollupProbesTo1h(ctx, t0, t0+hourMS); err != nil {
			t.Fatal(err)
		}
		var ts, okCount, total int64
		var avg float64
		if err := st.Reader().QueryRow(`SELECT ts, ok_count, total, avg_latency_ms FROM probe_results_1h`).Scan(&ts, &okCount, &total, &avg); err != nil {
			t.Fatal(err)
		}
		if ts != t0 || okCount != 2 || total != 3 || avg != 10 {
			t.Fatalf("round %d: got ts=%d ok=%d total=%d avg=%v", round, ts, okCount, total, avg)
		}
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM probe_results_1h`); n != 1 {
		t.Fatalf("probe_results_1h rows = %d", n)
	}
}

func TestDeleteSamplesBeforeInBatches(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "a")
	for id := int64(1); id <= 3; id++ {
		mustExec(t, st, `INSERT INTO series(id, device_id, metric, label) VALUES(?, ?, 'cpu.usage', ?)`, id, dev, id)
		for i := int64(0); i < 50; i++ {
			mustExec(t, st, `INSERT INTO samples_raw(series_id, ts, value) VALUES(?, ?, 1)`, id, t0-100000+i)
		}
		for i := int64(0); i < 5; i++ {
			mustExec(t, st, `INSERT INTO samples_raw(series_id, ts, value) VALUES(?, ?, 1)`, id, t0+i)
		}
	}
	// A batch size that does not divide the per-series counts exercises the
	// "stay on the same series in the next transaction" path.
	n, err := st.DeleteSamplesBefore(ctx, "samples_raw", t0, 7)
	if err != nil || n != 150 {
		t.Fatalf("deleted %d, %v; want 150", n, err)
	}
	if left := queryInt(t, st, `SELECT COUNT(*) FROM samples_raw`); left != 15 {
		t.Fatalf("%d rows left, want 15", left)
	}
	if left := queryInt(t, st, `SELECT COUNT(*) FROM samples_raw WHERE ts < ?`, t0); left != 0 {
		t.Fatalf("%d expired rows left", left)
	}
	if n, err := st.DeleteSamplesBefore(ctx, "samples_raw", t0, 7); err != nil || n != 0 {
		t.Fatalf("second pass deleted %d, %v", n, err)
	}

	mustExec(t, st, `INSERT INTO probes(id, device_id, name, kind, target, created_at) VALUES(1, ?, 'web', 'tcp', 'localhost:80', 0)`, dev)
	mustExec(t, st, `INSERT INTO probe_results_raw(probe_id, ts, ok, latency_ms, detail) VALUES(1, ?, 1, 1, '')`, t0-1)
	mustExec(t, st, `INSERT INTO probe_results_raw(probe_id, ts, ok, latency_ms, detail) VALUES(1, ?, 1, 1, '')`, t0+1)
	if n, err := st.DeleteSamplesBefore(ctx, "probe_results_raw", t0, 20000); err != nil || n != 1 {
		t.Fatalf("probe results deleted %d, %v; want 1", n, err)
	}

	if _, err := st.DeleteSamplesBefore(ctx, "users", t0, 10); err == nil {
		t.Fatal("unknown table must be rejected")
	}
}

func TestDeleteResolvedAlertsAndAudit(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "a")
	ins := `INSERT INTO alerts(device_id, key, kind, severity, title, detail, fired_at, resolved_at) VALUES(?, ?, 'metric', 'warning', 't', 'd', ?, ?)`
	mustExec(t, st, ins, dev, "k-firing", t0-1000, nil)
	mustExec(t, st, ins, dev, "k-old-1", t0-1000, t0-10)
	mustExec(t, st, ins, dev, "k-old-2", t0-1000, t0-5)
	mustExec(t, st, ins, dev, "k-recent", t0-1000, t0+10)
	n, err := st.DeleteResolvedAlertsBefore(ctx, t0, 1)
	if err != nil || n != 2 {
		t.Fatalf("alerts deleted %d, %v; want 2", n, err)
	}
	if left := queryInt(t, st, `SELECT COUNT(*) FROM alerts`); left != 2 {
		t.Fatalf("%d alerts left, want 2 (firing + recently resolved)", left)
	}

	for _, at := range []int64{t0 - 2, t0 - 1, t0 + 1} {
		mustExec(t, st, `INSERT INTO audit_log(at, username, ip, action, target, detail) VALUES(?, 'admin', '::1', 'login.ok', '', '{}')`, at)
	}
	n, err = st.DeleteAuditBefore(ctx, t0, 1)
	if err != nil || n != 2 {
		t.Fatalf("audit rows deleted %d, %v; want 2", n, err)
	}
	if left := queryInt(t, st, `SELECT COUNT(*) FROM audit_log`); left != 1 {
		t.Fatalf("%d audit rows left, want 1", left)
	}
}

func TestVacuumIntoIntegrityAndVersion(t *testing.T) {
	st, clk := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "a")
	st.AppendSamples([]SamplePoint{{dev, "cpu.usage", "", t0, 1}}) // still buffered

	file := filepath.Join(t.TempDir(), "copy.db")
	if err := st.VacuumInto(ctx, file); err != nil {
		t.Fatal(err)
	}
	if err := st.VacuumInto(ctx, file); err == nil {
		t.Fatal("VACUUM INTO an existing file must fail")
	}
	cp, err := Open(ctx, file, clock.Clock(clk))
	if err != nil {
		t.Fatal(err)
	}
	defer cp.Close()
	if n := queryInt(t, cp, `SELECT COUNT(*) FROM samples_raw`); n != 1 {
		t.Fatalf("snapshot has %d samples; buffered rows must be flushed first", n)
	}

	problems, err := st.IntegrityCheck(ctx)
	if err != nil || len(problems) != 0 {
		t.Fatalf("IntegrityCheck = %v, %v", problems, err)
	}
	if v, err := st.SchemaVersion(ctx); err != nil || v != 1 {
		t.Fatalf("SchemaVersion = %d, %v", v, err)
	}
}
```

- [ ] **Step 2: 运行测试，确认失败**

Run: `go test ./hub/store/ -run 'TestRollup|TestDelete|TestVacuum'`
Expected: 编译失败，输出包含 `st.RollupRawTo1m undefined`。

- [ ] **Step 3: 实现 `hub/store/rollup.go`**

```go
package store

import (
	"context"
	"database/sql"
)

// RollupRawTo1m aggregates samples_raw rows with fromMS <= ts < toMS into
// samples_1m. The series table drives the join so every series is a primary
// key range scan; series without data since fromMS are skipped.
func (s *Store) RollupRawTo1m(ctx context.Context, fromMS, toMS int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO samples_1m(series_id, ts, avg, max, n)
			SELECT r.series_id, r.ts - r.ts % 60000, AVG(r.value), MAX(r.value), COUNT(*)
			FROM series AS s CROSS JOIN samples_raw AS r
			WHERE r.series_id = s.id AND s.last_ts >= ?1 AND r.ts >= ?1 AND r.ts < ?2
			GROUP BY r.series_id, r.ts - r.ts % 60000`, fromMS, toMS)
		return err
	})
}

// Rollup1mTo1h aggregates samples_1m into samples_1h; the hourly average is
// weighted by the sample count of each minute.
func (s *Store) Rollup1mTo1h(ctx context.Context, fromMS, toMS int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO samples_1h(series_id, ts, avg, max, n)
			SELECT m.series_id, m.ts - m.ts % 3600000, SUM(m.avg * m.n) / SUM(m.n), MAX(m.max), SUM(m.n)
			FROM series AS s CROSS JOIN samples_1m AS m
			WHERE m.series_id = s.id AND s.last_ts >= ?1 AND m.ts >= ?1 AND m.ts < ?2
			GROUP BY m.series_id, m.ts - m.ts % 3600000`, fromMS, toMS)
		return err
	})
}

// RollupProbesTo1h aggregates probe_results_raw into probe_results_1h.
func (s *Store) RollupProbesTo1h(ctx context.Context, fromMS, toMS int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO probe_results_1h(probe_id, ts, ok_count, total, avg_latency_ms)
			SELECT r.probe_id, r.ts - r.ts % 3600000, SUM(r.ok), COUNT(*), AVG(r.latency_ms)
			FROM probes AS p CROSS JOIN probe_results_raw AS r
			WHERE r.probe_id = p.id AND r.ts >= ?1 AND r.ts < ?2
			GROUP BY r.probe_id, r.ts - r.ts % 3600000`, fromMS, toMS)
		return err
	})
}
```

- [ ] **Step 4: 实现 `hub/store/retention.go`**

```go
package store

import (
	"context"
	"database/sql"
	"fmt"
)

// retentionTables maps each time-series table to its key column and the
// table that lists the valid keys.
var retentionTables = map[string]struct{ keyCol, parent string }{
	"samples_raw":       {"series_id", "series"},
	"samples_1m":        {"series_id", "series"},
	"samples_1h":        {"series_id", "series"},
	"probe_results_raw": {"probe_id", "probes"},
	"probe_results_1h":  {"probe_id", "probes"},
}

// maxKeysPerTx bounds how many series one retention transaction visits, so a
// pass with nothing to delete does not hold the writer for long either.
const maxKeysPerTx = 2000

// DeleteSamplesBefore deletes rows older than cutoffMS from one time-series
// table, at most batch rows per transaction, and returns the total deleted.
func (s *Store) DeleteSamplesBefore(ctx context.Context, table string, cutoffMS int64, batch int) (int64, error) {
	meta, ok := retentionTables[table]
	if !ok {
		return 0, fmt.Errorf("store: %q is not a time-series table", table)
	}
	if batch < 1 {
		return 0, fmt.Errorf("store: batch must be positive")
	}
	ids, err := s.queryIDs(ctx, `SELECT id FROM `+meta.parent+` ORDER BY id`)
	if err != nil {
		return 0, err
	}
	del := fmt.Sprintf(`DELETE FROM %[1]s WHERE %[2]s = ?1 AND ts IN
		(SELECT ts FROM %[1]s WHERE %[2]s = ?1 AND ts < ?2 ORDER BY ts LIMIT ?3)`, table, meta.keyCol)

	var total int64
	i := 0
	for i < len(ids) {
		var deleted int64
		next := i
		err := s.Write(ctx, func(tx *sql.Tx) error {
			deleted, next = 0, i
			for visited := 0; next < len(ids) && deleted < int64(batch) && visited < maxKeysPerTx; visited++ {
				res, err := tx.ExecContext(ctx, del, ids[next], cutoffMS, int64(batch)-deleted)
				if err != nil {
					return err
				}
				n, err := res.RowsAffected()
				if err != nil {
					return err
				}
				deleted += n
				if deleted < int64(batch) {
					next++ // this key has no more expired rows
				}
			}
			return nil
		})
		if err != nil {
			return total, err
		}
		total += deleted
		i = next
	}
	return total, nil
}

func (s *Store) queryIDs(ctx context.Context, q string) ([]int64, error) {
	rows, err := s.r.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// deleteLoop repeats a "DELETE ... LIMIT ?"-style statement until it deletes
// fewer than batch rows. The statement takes (cutoffMS, batch).
func (s *Store) deleteLoop(ctx context.Context, stmt string, cutoffMS int64, batch int) (int64, error) {
	if batch < 1 {
		return 0, fmt.Errorf("store: batch must be positive")
	}
	var total int64
	for {
		var n int64
		err := s.Write(ctx, func(tx *sql.Tx) error {
			res, err := tx.ExecContext(ctx, stmt, cutoffMS, batch)
			if err != nil {
				return err
			}
			n, err = res.RowsAffected()
			return err
		})
		if err != nil {
			return total, err
		}
		total += n
		if n < int64(batch) {
			return total, nil
		}
	}
}

// DeleteResolvedAlertsBefore deletes alerts that were resolved before cutoffMS.
func (s *Store) DeleteResolvedAlertsBefore(ctx context.Context, cutoffMS int64, batch int) (int64, error) {
	return s.deleteLoop(ctx, `DELETE FROM alerts WHERE id IN
		(SELECT id FROM alerts WHERE resolved_at IS NOT NULL AND resolved_at < ? LIMIT ?)`, cutoffMS, batch)
}

// DeleteAuditBefore deletes audit log entries older than cutoffMS.
func (s *Store) DeleteAuditBefore(ctx context.Context, cutoffMS int64, batch int) (int64, error) {
	return s.deleteLoop(ctx, `DELETE FROM audit_log WHERE id IN
		(SELECT id FROM audit_log WHERE at < ? LIMIT ?)`, cutoffMS, batch)
}
```

- [ ] **Step 5: 实现 `hub/store/admin.go`**

```go
package store

import (
	"context"
	"database/sql"
)

// VacuumInto writes a consistent snapshot of the database to file, which
// must not exist yet. Buffered rows are committed first.
func (s *Store) VacuumInto(ctx context.Context, file string) error {
	return s.submit(ctx, writeOp{raw: func(db *sql.DB) error {
		_, err := db.ExecContext(ctx, `VACUUM INTO ?`, file)
		return err
	}})
}

// IntegrityCheck runs PRAGMA integrity_check and returns the problems it
// reports; the result is empty for a healthy database.
func (s *Store) IntegrityCheck(ctx context.Context) ([]string, error) {
	rows, err := s.r.QueryContext(ctx, `PRAGMA integrity_check`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var problems []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return nil, err
		}
		if line != "ok" {
			problems = append(problems, line)
		}
	}
	return problems, rows.Err()
}

// SchemaVersion returns PRAGMA user_version.
func (s *Store) SchemaVersion(ctx context.Context) (int, error) {
	var v int
	err := s.r.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&v)
	return v, err
}
```

- [ ] **Step 6: 运行测试，确认通过**

Run: `go test ./hub/store/`
Expected: `ok  	github.com/tsix2019/omniviewplus/hub/store`

- [ ] **Step 7: 提交**

```bash
git add hub/store
git commit -m "feat(hub): add downsampling, retention and snapshot primitives to the store"
```

---

### Task 9: 备份（`hub/maintenance/backup.go`）

**Files:**
- Create: `hub/maintenance/backup.go`
- Test: `hub/maintenance/backup_test.go`

**Interfaces:**
- Consumes：`store.Open(ctx, path, clk) (*store.Store, error)`、`(*store.Store).Close() error`、`(*store.Store).VacuumInto(ctx, file string) error`（目标文件已存在时报错；执行前会提交缓冲中的样本）、`(*store.Store).SetSetting(ctx, key, value) error`、`(*store.Store).GetSetting(ctx, key) (string, bool, error)`；`clock.Clock`、`clock.NewFake(start) *Fake`、`(*Fake).Advance(d)`。
- Produces（规格第 19 节的签名，不得改动）：

```go
package maintenance

type BackupInfo struct{ Name string; Size int64; CreatedAt int64 }
// Backup 在 dir 下生成 ovp-YYYYMMDD-HHMMSS.db（UTC），然后只保留最新的 keep 份。
func Backup(ctx context.Context, st *store.Store, dir string, keep int, clk clock.Clock) (BackupInfo, error)
// ListBackups 列出 dir 下文件名符合 ovp-YYYYMMDD-HHMMSS.db 的备份，最新的在前；目录不存在时返回空。
func ListBackups(dir string) ([]BackupInfo, error)
// BackupTo 把快照写到 file；file 已存在时报错，不覆盖。
func BackupTo(ctx context.Context, st *store.Store, file string) error

// 测试辅助（backup_test.go，Task 10 的测试也用）
const t0 = int64(1_800_000_000_000)                       // 2027-01-15T08:00:00Z
func newStore(t *testing.T) (*store.Store, *clock.Fake)   // 临时目录里的新库，自动 Close
```

`CreatedAt` 是文件名里的时间（UTC，精确到秒）对应的 Unix 毫秒。快照先写到 `<name>.tmp` 再改名，所以 `ListBackups` 永远看不到写了一半的文件。`master.key` 不在备份内（规格 8.6）。

- [ ] **Step 1: 写失败的测试**

`hub/maintenance/backup_test.go`：

```go
package maintenance

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

// t0 is 2027-01-15T08:00:00Z, aligned to a full hour.
const t0 = int64(1_800_000_000_000)

func newStore(t *testing.T) (*store.Store, *clock.Fake) {
	t.Helper()
	clk := clock.NewFake(time.UnixMilli(t0))
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "ovp.db"), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st, clk
}

func TestBackupCreatesRestorableSnapshot(t *testing.T) {
	st, clk := newStore(t)
	ctx := context.Background()
	if err := st.SetSetting(ctx, "k", "v"); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "backups")

	info, err := Backup(ctx, st, dir, 7, clk)
	if err != nil {
		t.Fatal(err)
	}
	if info.Name != "ovp-20270115-080000.db" || info.CreatedAt != t0 || info.Size <= 0 {
		t.Fatalf("info = %+v", info)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != info.Name {
		t.Fatalf("backup dir must contain exactly the snapshot, got %v", entries)
	}

	// The snapshot is a complete database. Open a copy so the backup
	// directory itself stays untouched.
	data, err := os.ReadFile(filepath.Join(dir, info.Name))
	if err != nil {
		t.Fatal(err)
	}
	restored := filepath.Join(t.TempDir(), "restored.db")
	if err := os.WriteFile(restored, data, 0o600); err != nil {
		t.Fatal(err)
	}
	cp, err := store.Open(ctx, restored, clk)
	if err != nil {
		t.Fatal(err)
	}
	v, ok, err := cp.GetSetting(ctx, "k")
	cp.Close()
	if err != nil || !ok || v != "v" {
		t.Fatalf("restored setting = %q, %v, %v", v, ok, err)
	}

	if _, err := Backup(ctx, st, dir, 7, clk); err == nil {
		t.Fatal("a second backup within the same second must not overwrite the first")
	}
}

func TestBackupKeepsNewest(t *testing.T) {
	st, clk := newStore(t)
	ctx := context.Background()
	dir := t.TempDir()
	for i := 0; i < 3; i++ {
		if _, err := Backup(ctx, st, dir, 2, clk); err != nil {
			t.Fatal(err)
		}
		clk.Advance(time.Hour)
	}
	list, err := ListBackups(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Name != "ovp-20270115-100000.db" || list[1].Name != "ovp-20270115-090000.db" {
		t.Fatalf("kept %+v", list)
	}
	if _, err := os.Stat(filepath.Join(dir, "ovp-20270115-080000.db")); !os.IsNotExist(err) {
		t.Fatal("the oldest backup must be pruned")
	}
}

func TestListBackupsIgnoresOtherFiles(t *testing.T) {
	if list, err := ListBackups(filepath.Join(t.TempDir(), "missing")); err != nil || len(list) != 0 {
		t.Fatalf("missing dir: %v, %v", list, err)
	}
	dir := t.TempDir()
	for _, name := range []string{"notes.txt", "ovp-20270115-080000.db.tmp", "ovp-bad.db", "ovp-20270114-235959.db"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("12345"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "ovp-20270113-000000.db"), 0o700); err != nil {
		t.Fatal(err)
	}
	list, err := ListBackups(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2027, 1, 14, 23, 59, 59, 0, time.UTC).UnixMilli()
	if len(list) != 1 || list[0].Name != "ovp-20270114-235959.db" || list[0].Size != 5 || list[0].CreatedAt != want {
		t.Fatalf("list = %+v", list)
	}
}

func TestBackupTo(t *testing.T) {
	st, _ := newStore(t)
	ctx := context.Background()
	file := filepath.Join(t.TempDir(), "sub", "manual.db")
	if err := BackupTo(ctx, st, file); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(file); err != nil || fi.Size() == 0 {
		t.Fatalf("backup file: %v", err)
	}
	err := BackupTo(ctx, st, file)
	if err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("err = %v, want an 'already exists' error", err)
	}
}
```

- [ ] **Step 2: 运行测试，确认失败**

Run: `go test ./hub/maintenance/`
Expected: 编译失败，输出包含 `undefined: Backup`。

- [ ] **Step 3: 实现 `hub/maintenance/backup.go`**

```go
// Package maintenance runs the hub's periodic jobs: downsampling, retention,
// the disk guard and backups.
package maintenance

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

type BackupInfo struct {
	Name      string
	Size      int64
	CreatedAt int64 // Unix milliseconds, taken from the file name
}

const backupLayout = "20060102-150405"

var backupNameRE = regexp.MustCompile(`^ovp-(\d{8}-\d{6})\.db$`)

// Backup writes a consistent snapshot to dir/ovp-YYYYMMDD-HHMMSS.db (UTC)
// and then prunes all but the newest keep snapshots.
func Backup(ctx context.Context, st *store.Store, dir string, keep int, clk clock.Clock) (BackupInfo, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return BackupInfo{}, fmt.Errorf("maintenance: %w", err)
	}
	now := clk.Now().UTC().Truncate(time.Second)
	name := "ovp-" + now.Format(backupLayout) + ".db"
	final := filepath.Join(dir, name)
	if _, err := os.Stat(final); err == nil {
		return BackupInfo{}, fmt.Errorf("maintenance: backup %s already exists", name)
	}
	tmp := final + ".tmp"
	_ = os.Remove(tmp)
	if err := st.VacuumInto(ctx, tmp); err != nil {
		_ = os.Remove(tmp)
		return BackupInfo{}, fmt.Errorf("maintenance: backup: %w", err)
	}
	_ = os.Chmod(tmp, 0o600)
	if err := os.Rename(tmp, final); err != nil {
		_ = os.Remove(tmp)
		return BackupInfo{}, fmt.Errorf("maintenance: backup: %w", err)
	}
	fi, err := os.Stat(final)
	if err != nil {
		return BackupInfo{}, fmt.Errorf("maintenance: backup: %w", err)
	}
	info := BackupInfo{Name: name, Size: fi.Size(), CreatedAt: now.UnixMilli()}

	if keep > 0 {
		list, err := ListBackups(dir)
		if err != nil {
			return info, err
		}
		for _, old := range list[min(keep, len(list)):] {
			_ = os.Remove(filepath.Join(dir, old.Name))
		}
	}
	return info, nil
}

// ListBackups returns the snapshots in dir, newest first.
func ListBackups(dir string) ([]BackupInfo, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("maintenance: %w", err)
	}
	var out []BackupInfo
	for _, e := range entries {
		m := backupNameRE.FindStringSubmatch(e.Name())
		if m == nil || !e.Type().IsRegular() {
			continue
		}
		at, err := time.ParseInLocation(backupLayout, m[1], time.UTC)
		if err != nil {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, BackupInfo{Name: e.Name(), Size: fi.Size(), CreatedAt: at.UnixMilli()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	return out, nil
}

// BackupTo writes a snapshot to file. It refuses to overwrite.
func BackupTo(ctx context.Context, st *store.Store, file string) error {
	if _, err := os.Stat(file); err == nil {
		return fmt.Errorf("maintenance: %s already exists", file)
	}
	if dir := filepath.Dir(file); dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("maintenance: %w", err)
		}
	}
	if err := st.VacuumInto(ctx, file); err != nil {
		return fmt.Errorf("maintenance: backup: %w", err)
	}
	_ = os.Chmod(file, 0o600)
	return nil
}
```

- [ ] **Step 4: 运行测试，确认通过**

Run: `go test ./hub/maintenance/`
Expected: `ok  	github.com/tsix2019/omniviewplus/hub/maintenance`

- [ ] **Step 5: 提交**

```bash
git add hub/maintenance
git commit -m "feat(hub): add VACUUM INTO backups with pruning"
```

---

### Task 10: 维护协程：降采样、补算、保留期、磁盘保护、定时备份（`hub/maintenance`）

**Files:**
- Create: `hub/maintenance/runner.go`
- Create: `hub/maintenance/diskfree_unix.go`
- Create: `hub/maintenance/diskfree_windows.go`
- Create: `hub/maintenance/diskfree_other.go`
- Test: `hub/maintenance/runner_test.go`

**Interfaces:**
- Consumes：
  - `hub/store`：`RollupRawTo1m(ctx, fromMS, toMS int64) error`、`Rollup1mTo1h(ctx, fromMS, toMS int64) error`、`RollupProbesTo1h(ctx, fromMS, toMS int64) error`（区间 `[from, to)`，幂等）；`DeleteSamplesBefore(ctx, table string, cutoffMS int64, batch int) (int64, error)`（`table` ∈ `samples_raw`、`samples_1m`、`samples_1h`、`probe_results_raw`、`probe_results_1h`）；`DeleteResolvedAlertsBefore(ctx, cutoffMS int64, batch int) (int64, error)`；`DeleteAuditBefore(ctx, cutoffMS int64, batch int) (int64, error)`；`TakeRawDirtyMin() (tsMS int64, ok bool)`；`SetSampleWritesPaused(bool)`、`SampleWritesPaused() bool`；`GetSetting`、`SetSetting`；测试里还用 `CreateDevice(ctx, name, group, tokenHash, fingerprint) (int64, error)`、`AppendSamples([]store.SamplePoint)`（`SamplePoint{DeviceID, Metric, Label, TS, Value}`）、`Flush(ctx)`、`Write(ctx, fn)`、`Reader()`。
  - 本包 Task 9：`Backup(ctx, st, dir, keep, clk) (BackupInfo, error)`、`ListBackups(dir) ([]BackupInfo, error)`；测试辅助 `newStore(t) (*store.Store, *clock.Fake)`、常量 `t0`。
  - `clock.Clock`：`Now()`、`NewTicker(d)`。
- Produces：

```go
type Options struct {
    Store  *store.Store
    Clock  clock.Clock
    Logger *slog.Logger          // nil 时用 slog.Default()

    DataDir   string             // 磁盘保护检查的目录
    MinFreeMB int                // 0 关闭磁盘保护
    FreeBytes func(dir string) (uint64, error)   // nil 时用 DiskFree

    RetentionRaw, RetentionM1, RetentionH1, RetentionAlerts, RetentionAudit time.Duration

    BackupDir      string
    BackupInterval time.Duration // 0 关闭定时备份
    BackupKeep     int
}
type Runner struct{ /* … */ }
func New(o Options) *Runner
// Tick 执行一轮维护，now 是这一轮的「当前时间」。所有步骤幂等，可重复调用。
func (r *Runner) Tick(ctx context.Context, now time.Time) error
// Run 立即执行一次 Tick（即启动补算），之后每分钟一次，直到 ctx 结束。
func (r *Runner) Run(ctx context.Context)
// DiskFree 返回 dir 所在文件系统对当前用户可用的字节数。
func DiskFree(dir string) (uint64, error)
```

`Tick` 的步骤（规格 8.5、8.4）：

1. **磁盘保护**：可用空间低于 `MinFreeMB` 时调用 `SetSampleWritesPaused(true)`，恢复后调回 `false`；状态变化时记日志。
2. **原始 → 1 分钟**：聚合区间 `[from, 当前分钟起点)`。`from` 取三者最小值：上次的进度（`settings` 表 `maint.rollup_1m`）；`TakeRawDirtyMin()` 所在分钟（补传的旧样本会让已聚合的分钟重算）；本进程第一次 `Tick` 时还要加上「现在 − 1 小时」（崩溃前可能有迟到样本没来得及重算）。按每段最多 1 小时分块，每块一个事务。
3. **1 分钟 → 1 小时**、**探测结果 → 1 小时**：整点过后（或本进程第一次 `Tick`）运行，区间 `[min(进度, 当前小时起点 − 2 小时), 当前小时起点)`。每次都重算最近两个完整小时，是因为最多迟到 1 小时的补传样本可能落在上上个小时。进度键 `maint.rollup_1h`、`maint.rollup_probe_1h`；每段最多 24 小时。
4. **保留期**：距上次运行满 5 分钟时，按各自保留期分批删除（每批 20000 行）。`probe_results_raw` 用 `RetentionRaw`，`probe_results_1h` 用 `RetentionH1`。
5. **定时备份**：`BackupInterval > 0` 且距上次备份（进程刚启动时取备份目录里最新一份的时间）满一个间隔时调用 `Backup`；目录里没有任何备份时立即备份一次。磁盘保护触发期间跳过。

没有进度记录时（新库或首次升级）的起点：1 分钟取「现在 − RetentionRaw」，1 小时取「现在 − RetentionM1」，探测取「现在 − RetentionRaw」。用 `settings` 表记录进度而不是查聚合表的最大 `ts`，原因见「规格澄清」第 4 条。

- [ ] **Step 1: 写失败的测试**

`hub/maintenance/runner_test.go`：

```go
package maintenance

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

func newRunner(t *testing.T, st *store.Store, clk *clock.Fake, mutate func(o *Options)) *Runner {
	t.Helper()
	o := Options{
		Store: st, Clock: clk, DataDir: t.TempDir(),
		FreeBytes:    func(string) (uint64, error) { return 1 << 40, nil },
		RetentionRaw: 24 * time.Hour, RetentionM1: 168 * time.Hour, RetentionH1: 8760 * time.Hour,
		RetentionAlerts: 2160 * time.Hour, RetentionAudit: 4320 * time.Hour,
	}
	if mutate != nil {
		mutate(&o)
	}
	return New(o)
}

func at(ms int64) time.Time { return time.UnixMilli(ms) }

func exec(t *testing.T, st *store.Store, q string, args ...any) {
	t.Helper()
	err := st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(q, args...)
		return err
	})
	if err != nil {
		t.Fatalf("exec %q: %v", q, err)
	}
}

func count(t *testing.T, st *store.Store, q string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := st.Reader().QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatalf("query %q: %v", q, err)
	}
	return n
}

type agg struct {
	TS       int64
	Avg, Max float64
	N        int64
}

func readAgg(t *testing.T, st *store.Store, table string) []agg {
	t.Helper()
	rows, err := st.Reader().Query(`SELECT ts, avg, max, n FROM ` + table + ` ORDER BY series_id, ts`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []agg
	for rows.Next() {
		var a agg
		if err := rows.Scan(&a.TS, &a.Avg, &a.Max, &a.N); err != nil {
			t.Fatal(err)
		}
		out = append(out, a)
	}
	return out
}

// seed creates a device and commits cpu.usage samples given as (offset from t0 in ms, value) pairs.
func seed(t *testing.T, st *store.Store, pairs ...float64) int64 {
	t.Helper()
	ctx := context.Background()
	dev, err := st.CreateDevice(ctx, "a", "", "hash-a", "")
	if err != nil {
		t.Fatal(err)
	}
	add(t, st, dev, pairs...)
	return dev
}

func add(t *testing.T, st *store.Store, dev int64, pairs ...float64) {
	t.Helper()
	var pts []store.SamplePoint
	for i := 0; i+1 < len(pairs); i += 2 {
		pts = append(pts, store.SamplePoint{DeviceID: dev, Metric: "cpu.usage", TS: t0 + int64(pairs[i]), Value: pairs[i+1]})
	}
	st.AppendSamples(pts)
	if err := st.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestTickRollsUpCompleteMinutesIdempotently(t *testing.T) {
	st, clk := newStore(t)
	ctx := context.Background()
	seed(t, st, 0, 10, 30_000, 30, 60_000, 50, 130_000, 70)
	r := newRunner(t, st, clk, nil)

	now := at(t0 + 2*minuteMS + 10_000)
	want := []agg{{t0, 20, 30, 2}, {t0 + minuteMS, 50, 50, 1}}
	for round := 0; round < 2; round++ {
		if err := r.Tick(ctx, now); err != nil {
			t.Fatal(err)
		}
		if got := readAgg(t, st, "samples_1m"); !reflect.DeepEqual(got, want) {
			t.Fatalf("round %d: samples_1m = %+v (the running minute must not be aggregated)", round, got)
		}
	}
	if v, _, _ := st.GetSetting(ctx, "maint.rollup_1m"); v != strconv.FormatInt(t0+2*minuteMS, 10) {
		t.Fatalf("progress = %s", v)
	}

	if err := r.Tick(ctx, at(t0+3*minuteMS+1000)); err != nil {
		t.Fatal(err)
	}
	want = append(want, agg{t0 + 2*minuteMS, 70, 70, 1})
	if got := readAgg(t, st, "samples_1m"); !reflect.DeepEqual(got, want) {
		t.Fatalf("after the next minute: %+v", got)
	}
}

func TestLateSamplesAreRolledUpAgain(t *testing.T) {
	st, clk := newStore(t)
	ctx := context.Background()
	dev := seed(t, st, 10_000, 10)
	r := newRunner(t, st, clk, nil)
	if err := r.Tick(ctx, at(t0+5*minuteMS)); err != nil {
		t.Fatal(err)
	}
	if got := readAgg(t, st, "samples_1m"); !reflect.DeepEqual(got, []agg{{t0, 10, 10, 1}}) {
		t.Fatalf("before backfill: %+v", got)
	}
	// A reconnecting agent backfills a sample for a minute that is already aggregated.
	add(t, st, dev, 20_000, 30)
	if err := r.Tick(ctx, at(t0+6*minuteMS)); err != nil {
		t.Fatal(err)
	}
	if got := readAgg(t, st, "samples_1m"); !reflect.DeepEqual(got, []agg{{t0, 20, 30, 2}}) {
		t.Fatalf("after backfill: %+v", got)
	}
}

func TestHourlyRollupRunsAfterTheHour(t *testing.T) {
	st, clk := newStore(t)
	ctx := context.Background()
	dev := seed(t, st, 10_000, 10, 40*60_000, 30)
	exec(t, st, `INSERT INTO probes(id, device_id, name, kind, target, created_at) VALUES(1, ?, 'web', 'tcp', 'localhost:80', 0)`, dev)
	exec(t, st, `INSERT INTO probe_results_raw(probe_id, ts, ok, latency_ms, detail) VALUES(1, ?, 1, 8, '')`, t0+1000)
	r := newRunner(t, st, clk, nil)

	if err := r.Tick(ctx, at(t0+59*minuteMS)); err != nil {
		t.Fatal(err)
	}
	if n := count(t, st, `SELECT COUNT(*) FROM samples_1h`) + count(t, st, `SELECT COUNT(*) FROM probe_results_1h`); n != 0 {
		t.Fatalf("%d hourly rows before the hour is complete", n)
	}
	for round := 0; round < 2; round++ {
		if err := r.Tick(ctx, at(t0+hourMS+30_000)); err != nil {
			t.Fatal(err)
		}
		if got := readAgg(t, st, "samples_1h"); !reflect.DeepEqual(got, []agg{{t0, 20, 30, 2}}) {
			t.Fatalf("round %d: samples_1h = %+v", round, got)
		}
		if n := count(t, st, `SELECT COUNT(*) FROM probe_results_1h WHERE ts = ? AND ok_count = 1 AND total = 1`, t0); n != 1 {
			t.Fatalf("round %d: probe_results_1h row missing", round)
		}
	}
}

func TestCatchUpAfterDowntime(t *testing.T) {
	st, clk := newStore(t)
	ctx := context.Background()
	seed(t, st, 10*60_000, 1, 3*3_600_000, 2)
	// The hub last ran at t0 and comes back five and a half hours later.
	if err := st.SetSetting(ctx, "maint.rollup_1m", strconv.FormatInt(t0, 10)); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting(ctx, "maint.rollup_1h", strconv.FormatInt(t0, 10)); err != nil {
		t.Fatal(err)
	}
	r := newRunner(t, st, clk, nil)
	now := t0 + 5*hourMS + 30*minuteMS
	if err := r.Tick(ctx, at(now)); err != nil {
		t.Fatal(err)
	}
	if got := readAgg(t, st, "samples_1m"); !reflect.DeepEqual(got, []agg{{t0 + 10*minuteMS, 1, 1, 1}, {t0 + 3*hourMS, 2, 2, 1}}) {
		t.Fatalf("samples_1m = %+v", got)
	}
	if got := readAgg(t, st, "samples_1h"); !reflect.DeepEqual(got, []agg{{t0, 1, 1, 1}, {t0 + 3*hourMS, 2, 2, 1}}) {
		t.Fatalf("samples_1h = %+v", got)
	}
	if v, _, _ := st.GetSetting(ctx, "maint.rollup_1m"); v != strconv.FormatInt(now, 10) {
		t.Fatalf("1m progress = %s, want %d", v, now)
	}
	if v, _, _ := st.GetSetting(ctx, "maint.rollup_1h"); v != strconv.FormatInt(t0+5*hourMS, 10) {
		t.Fatalf("1h progress = %s", v)
	}
}

func TestRetentionRunsEveryFiveMinutes(t *testing.T) {
	st, clk := newStore(t)
	ctx := context.Background()
	dev, _ := st.CreateDevice(ctx, "a", "", "hash-a", "")
	exec(t, st, `INSERT INTO series(id, device_id, metric) VALUES(1, ?, 'cpu.usage')`, dev)
	day := int64(24 * 3_600_000)
	exec(t, st, `INSERT INTO samples_raw(series_id, ts, value) VALUES(1, ?, 1)`, t0-day-hourMS) // expired
	exec(t, st, `INSERT INTO samples_raw(series_id, ts, value) VALUES(1, ?, 1)`, t0-hourMS)     // kept
	exec(t, st, `INSERT INTO samples_1m(series_id, ts, avg, max, n) VALUES(1, ?, 1, 1, 1)`, t0-8*day)
	exec(t, st, `INSERT INTO samples_1m(series_id, ts, avg, max, n) VALUES(1, ?, 1, 1, 1)`, t0-6*day)
	exec(t, st, `INSERT INTO samples_1h(series_id, ts, avg, max, n) VALUES(1, ?, 1, 1, 1)`, t0-366*day)
	exec(t, st, `INSERT INTO samples_1h(series_id, ts, avg, max, n) VALUES(1, ?, 1, 1, 1)`, t0-364*day)
	alert := `INSERT INTO alerts(device_id, key, kind, severity, title, detail, fired_at, resolved_at) VALUES(?, ?, 'metric', 'warning', 't', 'd', ?, ?)`
	exec(t, st, alert, dev, "old", t0-100*day, t0-91*day)
	exec(t, st, alert, dev, "recent", t0-100*day, t0-89*day)
	exec(t, st, alert, dev, "firing", t0-100*day, nil)
	audit := `INSERT INTO audit_log(at, username, ip, action, target, detail) VALUES(?, 'admin', '::1', 'login.ok', '', '{}')`
	exec(t, st, audit, t0-181*day)
	exec(t, st, audit, t0-179*day)

	r := newRunner(t, st, clk, nil)
	if err := r.Tick(ctx, at(t0)); err != nil {
		t.Fatal(err)
	}
	for table, want := range map[string]int64{"samples_raw": 1, "samples_1m": 1, "samples_1h": 1, "alerts": 2, "audit_log": 1} {
		if n := count(t, st, `SELECT COUNT(*) FROM `+table); n != want {
			t.Errorf("%s: %d rows left, want %d", table, n, want)
		}
	}

	// Retention is not due again until five minutes have passed.
	exec(t, st, `INSERT INTO samples_raw(series_id, ts, value) VALUES(1, ?, 1)`, t0-2*day)
	if err := r.Tick(ctx, at(t0+minuteMS)); err != nil {
		t.Fatal(err)
	}
	if n := count(t, st, `SELECT COUNT(*) FROM samples_raw`); n != 2 {
		t.Fatalf("retention ran too early: %d rows", n)
	}
	if err := r.Tick(ctx, at(t0+5*minuteMS)); err != nil {
		t.Fatal(err)
	}
	if n := count(t, st, `SELECT COUNT(*) FROM samples_raw`); n != 1 {
		t.Fatalf("retention did not run after five minutes: %d rows", n)
	}
}

func TestDiskGuardPausesAndResumes(t *testing.T) {
	st, clk := newStore(t)
	ctx := context.Background()
	free := uint64(100 << 20)
	var freeErr error
	r := newRunner(t, st, clk, func(o *Options) {
		o.MinFreeMB = 200
		o.FreeBytes = func(string) (uint64, error) { return free, freeErr }
	})
	if err := r.Tick(ctx, at(t0)); err != nil {
		t.Fatal(err)
	}
	if !st.SampleWritesPaused() {
		t.Fatal("100 MB free with min_free_mb=200 must pause sample writes")
	}
	freeErr = errors.New("statfs failed")
	if err := r.Tick(ctx, at(t0+minuteMS)); err == nil {
		t.Fatal("a failing free-space check must be reported")
	}
	if !st.SampleWritesPaused() {
		t.Fatal("a failed check must not change the state")
	}
	free, freeErr = 1<<30, nil
	if err := r.Tick(ctx, at(t0+2*minuteMS)); err != nil {
		t.Fatal(err)
	}
	if st.SampleWritesPaused() {
		t.Fatal("writes must resume once space is back")
	}
}

func TestScheduledBackups(t *testing.T) {
	st, clk := newStore(t)
	ctx := context.Background()
	dir := t.TempDir()
	opts := func(o *Options) {
		o.BackupDir, o.BackupInterval, o.BackupKeep = dir, 24*time.Hour, 2
	}
	r := newRunner(t, st, clk, opts)
	names := func() []string {
		list, err := ListBackups(dir)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, b := range list {
			out = append(out, b.Name)
		}
		return out
	}
	tick := func(r *Runner) {
		t.Helper()
		if err := r.Tick(ctx, clk.Now()); err != nil {
			t.Fatal(err)
		}
	}

	tick(r) // no backup yet: take one immediately
	clk.Advance(time.Hour)
	tick(r) // not due
	if got := names(); !reflect.DeepEqual(got, []string{"ovp-20270115-080000.db"}) {
		t.Fatalf("after 1h: %v", got)
	}
	clk.Advance(23 * time.Hour)
	tick(r)
	clk.Advance(24 * time.Hour)
	tick(r)
	if got := names(); !reflect.DeepEqual(got, []string{"ovp-20270117-080000.db", "ovp-20270116-080000.db"}) {
		t.Fatalf("after 3 days with keep=2: %v", got)
	}

	// A restarted hub looks at the newest file instead of backing up again.
	clk.Advance(time.Hour)
	tick(newRunner(t, st, clk, opts))
	if got := names(); len(got) != 2 || got[0] != "ovp-20270117-080000.db" {
		t.Fatalf("restart must not trigger a backup: %v", got)
	}
}

func TestRunStopsWhenContextEnds(t *testing.T) {
	st, clk := newStore(t)
	r := newRunner(t, st, clk, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan struct{})
	go func() {
		r.Run(ctx)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second): // watchdog only; Run returns immediately
		t.Fatal("Run did not return after its context was cancelled")
	}
}
```

- [ ] **Step 2: 运行测试，确认失败**

Run: `go test ./hub/maintenance/`
Expected: 编译失败，输出包含 `undefined: Options`。

- [ ] **Step 3: 实现三个 `DiskFree`**

`hub/maintenance/diskfree_unix.go`：

```go
//go:build linux || darwin || freebsd

package maintenance

import "golang.org/x/sys/unix"

// DiskFree returns the bytes available to the current user on the file
// system that holds dir.
func DiskFree(dir string) (uint64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return 0, err
	}
	return uint64(st.Bavail) * uint64(st.Bsize), nil
}
```

`hub/maintenance/diskfree_windows.go`：

```go
//go:build windows

package maintenance

import "golang.org/x/sys/windows"

// DiskFree returns the bytes available to the current user on the volume
// that holds dir.
func DiskFree(dir string) (uint64, error) {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, err
	}
	var free, total, totalFree uint64
	if err := windows.GetDiskFreeSpaceEx(p, &free, &total, &totalFree); err != nil {
		return 0, err
	}
	return free, nil
}
```

`hub/maintenance/diskfree_other.go`：

```go
//go:build !linux && !darwin && !freebsd && !windows

package maintenance

import "math"

// DiskFree is not implemented on this platform; reporting unlimited space
// leaves the disk guard inactive.
func DiskFree(dir string) (uint64, error) { return math.MaxUint64, nil }
```

- [ ] **Step 4: 实现 `hub/maintenance/runner.go`**

```go
package maintenance

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

const (
	minuteMS = int64(60_000)
	hourMS   = int64(3_600_000)

	tickEvery      = time.Minute
	retentionEvery = 5 * time.Minute
	retentionBatch = 20000

	// maxLateMS is the oldest report ingest accepts (age_ms limit), so no
	// sample can arrive later than this.
	maxLateMS = hourMS

	keyRollup1m     = "maint.rollup_1m"
	keyRollup1h     = "maint.rollup_1h"
	keyRollupProbes = "maint.rollup_probe_1h"
)

type Options struct {
	Store  *store.Store
	Clock  clock.Clock
	Logger *slog.Logger // nil = slog.Default()

	DataDir   string
	MinFreeMB int // 0 disables the disk guard
	FreeBytes func(dir string) (uint64, error)

	RetentionRaw, RetentionM1, RetentionH1, RetentionAlerts, RetentionAudit time.Duration

	BackupDir      string
	BackupInterval time.Duration // 0 disables scheduled backups
	BackupKeep     int
}

// Runner owns the periodic maintenance work. Tick is not safe for concurrent use.
type Runner struct {
	o   Options
	log *slog.Logger

	started       bool  // false until the first Tick has rolled up
	dirty         int64 // earliest raw timestamp still to be rolled up; 0 = none
	lastRetention time.Time
	lastBackup    time.Time
}

func New(o Options) *Runner {
	if o.FreeBytes == nil {
		o.FreeBytes = DiskFree
	}
	log := o.Logger
	if log == nil {
		log = slog.Default()
	}
	return &Runner{o: o, log: log}
}

// Run ticks once right away (this is the catch-up after a restart) and then
// once a minute until ctx is done.
func (r *Runner) Run(ctx context.Context) {
	t := r.o.Clock.NewTicker(tickEvery)
	defer t.Stop()
	for {
		if err := r.Tick(ctx, r.o.Clock.Now()); err != nil && ctx.Err() == nil {
			r.log.Error("maintenance tick failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C():
		}
	}
}

// Tick runs one maintenance round as of now. Every step is idempotent.
func (r *Runner) Tick(ctx context.Context, now time.Time) error {
	var errs []error
	errs = append(errs, r.diskGuard())
	errs = append(errs, r.rollup(ctx, now))
	if r.lastRetention.IsZero() || now.Sub(r.lastRetention) >= retentionEvery {
		r.lastRetention = now
		errs = append(errs, r.retention(ctx, now))
	}
	errs = append(errs, r.backup(ctx, now))
	return errors.Join(errs...)
}

func (r *Runner) diskGuard() error {
	if r.o.MinFreeMB <= 0 {
		return nil
	}
	free, err := r.o.FreeBytes(r.o.DataDir)
	if err != nil {
		return fmt.Errorf("maintenance: disk guard: %w", err)
	}
	low := free < uint64(r.o.MinFreeMB)<<20
	if low == r.o.Store.SampleWritesPaused() {
		return nil
	}
	r.o.Store.SetSampleWritesPaused(low)
	if low {
		r.log.Warn("low disk space: sample writes paused", "free_mb", free>>20, "min_free_mb", r.o.MinFreeMB)
	} else {
		r.log.Info("disk space recovered: sample writes resumed", "free_mb", free>>20)
	}
	return nil
}

func floor(ms, step int64) int64 { return ms - ms%step }

// progress reads a rollup watermark from the settings table.
func (r *Runner) progress(ctx context.Context, key string, fallback int64) (int64, error) {
	v, ok, err := r.o.Store.GetSetting(ctx, key)
	if err != nil {
		return 0, err
	}
	if !ok {
		return fallback, nil
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return fallback, nil
	}
	return n, nil
}

// advance rolls up [from, to) in chunks of at most step and records the
// watermark after each chunk.
func (r *Runner) advance(ctx context.Context, key string, from, to, step int64, fn func(context.Context, int64, int64) error) error {
	for from < to {
		end := min(from+step, to)
		if err := fn(ctx, from, end); err != nil {
			return err
		}
		if err := r.o.Store.SetSetting(ctx, key, strconv.FormatInt(end, 10)); err != nil {
			return err
		}
		from = end
	}
	return nil
}

func (r *Runner) rollup(ctx context.Context, now time.Time) error {
	st := r.o.Store
	nowMS := now.UnixMilli()
	first := !r.started

	// raw -> 1m, up to the start of the running minute.
	to := floor(nowMS, minuteMS)
	from, err := r.progress(ctx, keyRollup1m, floor(nowMS-r.o.RetentionRaw.Milliseconds(), minuteMS))
	if err != nil {
		return err
	}
	if first {
		// Late samples committed shortly before a crash may not have been
		// re-aggregated; redo everything that could still have been late.
		from = min(from, floor(nowMS-maxLateMS, minuteMS))
	}
	if d, ok := st.TakeRawDirtyMin(); ok && (r.dirty == 0 || d < r.dirty) {
		r.dirty = d
	}
	if r.dirty != 0 {
		from = min(from, floor(r.dirty, minuteMS))
	}
	if err := r.advance(ctx, keyRollup1m, from, to, hourMS, st.RollupRawTo1m); err != nil {
		return err
	}
	r.dirty = 0

	// 1m -> 1h and probe results -> 1h, once a new hour is complete. The
	// last two complete hours are always redone to pick up late samples.
	hto := floor(nowMS, hourMS)
	hwm, err := r.progress(ctx, keyRollup1h, floor(nowMS-r.o.RetentionM1.Milliseconds(), hourMS))
	if err != nil {
		return err
	}
	if first || hto > hwm {
		if err := r.advance(ctx, keyRollup1h, min(hwm, hto-2*hourMS), hto, 24*hourMS, st.Rollup1mTo1h); err != nil {
			return err
		}
	}
	pwm, err := r.progress(ctx, keyRollupProbes, floor(nowMS-r.o.RetentionRaw.Milliseconds(), hourMS))
	if err != nil {
		return err
	}
	if first || hto > pwm {
		if err := r.advance(ctx, keyRollupProbes, min(pwm, hto-2*hourMS), hto, 24*hourMS, st.RollupProbesTo1h); err != nil {
			return err
		}
	}
	r.started = true
	return nil
}

func (r *Runner) retention(ctx context.Context, now time.Time) error {
	st := r.o.Store
	cutoff := func(d time.Duration) int64 { return now.Add(-d).UnixMilli() }
	var errs []error
	for _, x := range []struct {
		table string
		keep  time.Duration
	}{
		{"samples_raw", r.o.RetentionRaw},
		{"samples_1m", r.o.RetentionM1},
		{"samples_1h", r.o.RetentionH1},
		{"probe_results_raw", r.o.RetentionRaw},
		{"probe_results_1h", r.o.RetentionH1},
	} {
		if _, err := st.DeleteSamplesBefore(ctx, x.table, cutoff(x.keep), retentionBatch); err != nil {
			errs = append(errs, fmt.Errorf("maintenance: retention %s: %w", x.table, err))
		}
	}
	if _, err := st.DeleteResolvedAlertsBefore(ctx, cutoff(r.o.RetentionAlerts), retentionBatch); err != nil {
		errs = append(errs, fmt.Errorf("maintenance: retention alerts: %w", err))
	}
	if _, err := st.DeleteAuditBefore(ctx, cutoff(r.o.RetentionAudit), retentionBatch); err != nil {
		errs = append(errs, fmt.Errorf("maintenance: retention audit_log: %w", err))
	}
	return errors.Join(errs...)
}

func (r *Runner) backup(ctx context.Context, now time.Time) error {
	if r.o.BackupInterval <= 0 || r.o.Store.SampleWritesPaused() {
		return nil
	}
	if r.lastBackup.IsZero() {
		list, err := ListBackups(r.o.BackupDir)
		if err != nil {
			return err
		}
		if len(list) > 0 {
			r.lastBackup = time.UnixMilli(list[0].CreatedAt)
		}
	}
	if !r.lastBackup.IsZero() && now.Sub(r.lastBackup) < r.o.BackupInterval {
		return nil
	}
	info, err := Backup(ctx, r.o.Store, r.o.BackupDir, r.o.BackupKeep, r.o.Clock)
	if err != nil {
		return err
	}
	r.lastBackup = now
	r.log.Info("backup written", "name", info.Name, "bytes", info.Size)
	return nil
}
```

- [ ] **Step 5: 整理依赖并运行测试**

Run: `go mod tidy && go test ./hub/maintenance/`
Expected: `ok  	github.com/tsix2019/omniviewplus/hub/maintenance`

- [ ] **Step 6: 确认三个平台都能编译**

Run: `GOOS=linux go vet ./hub/maintenance/ && GOOS=windows go vet ./hub/maintenance/ && GOOS=darwin go vet ./hub/maintenance/`
Expected: 没有输出，退出码 0。

- [ ] **Step 7: 提交**

```bash
git add hub/maintenance go.mod go.sum
git commit -m "feat(hub): add maintenance runner for rollups, retention, disk guard and backups"
```

---

### Task 11: 令牌工具与每连接限流（`hub/ingest`）

**Files:**
- Create: `hub/ingest/token.go`
- Create: `hub/ingest/limiter.go`
- Test: `hub/ingest/token_test.go`、`hub/ingest/limiter_test.go`

**Interfaces:**
- Consumes: 无（只用标准库）。
- Produces：

```go
package ingest

// 规格第 19 节的签名
func NewToken(prefix string) (plain string, hash string)   // plain = prefix + 43 个 base64url 字符（32 字节随机数）
func HashToken(plain string) string                        // SHA-256 十六进制（64 字符小写）

// 新增的导出常量
const ( PrefixDevice = "ovp_dev_"; PrefixEnroll = "ovp_enr_"; PrefixAPI = "ovp_pat_" )

// 包内（Task 12、13 使用）
func validToken(s, prefix string) bool        // 前缀正确且后面恰好 43 个 [A-Za-z0-9_-]
func validFingerprint(s string) bool          // 恰好 64 个小写十六进制字符

type frameKind int
const ( kindReport frameKind = iota; kindHardware; kindNetInfo )
type limits struct {
    reportEvery   time.Duration; reportBurst   int   // 默认 500ms、600
    hardwareEvery time.Duration; hardwareBurst int   // 默认 30s、2
    netInfoEvery  time.Duration; netInfoBurst  int   // 默认 15s、4
    grace, quiet  time.Duration                       // 默认 30s、5s
}
func defaultLimits() limits
type limiter struct{ /* … */ }
func newLimiter(l limits, now time.Time) *limiter
// allow 报告这一帧能否处理；kick 为 true 表示该连接已连续超限满 grace，应以 4029 断开。
func (m *limiter) allow(k frameKind, now time.Time) (ok bool, kick bool)
```

限流语义（规格 6.3，细化见「规格澄清」第 6、7 条）：

- 每种帧一个令牌桶：`Report` 每 500ms 补 1 个（即每秒 2 帧），`Hardware` 每 30 秒补 1 个（每分钟 2 帧），`NetInfo` 每 15 秒补 1 个（每分钟 4 帧）。桶初始是满的。
- `Report` 的桶容量是 600 而不是 2：采集端重连后要补发断线期间缓存的报告，缓存上限是 `max(120, 600/间隔秒)` 条（规格 6.2 第 6 条），容量必须容得下这一次突发；长期速率仍然是每秒 2 帧。
- 没有令牌的帧被丢弃。「连续超限」的定义：被丢弃的帧之间间隔不超过 `quiet`（5 秒）就算同一段；一段持续满 `grace`（30 秒）时 `kick` 为 true。
- 所有时间都由调用方传入（来自 `clock.Clock`），桶用整数纳秒计算，没有浮点误差。

- [ ] **Step 1: 写失败的测试**

`hub/ingest/token_test.go`：

```go
package ingest

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

func TestNewTokenFormatAndHash(t *testing.T) {
	seen := map[string]bool{}
	for _, prefix := range []string{PrefixDevice, PrefixEnroll, PrefixAPI} {
		plain, hash := NewToken(prefix)
		if !strings.HasPrefix(plain, prefix) || len(plain) != len(prefix)+43 {
			t.Fatalf("token %q has the wrong shape", plain)
		}
		if !validToken(plain, prefix) {
			t.Fatalf("validToken rejects a fresh token %q", plain)
		}
		sum := sha256.Sum256([]byte(plain))
		if hash != hex.EncodeToString(sum[:]) || hash != HashToken(plain) || len(hash) != 64 {
			t.Fatalf("hash mismatch for %q", plain)
		}
		if seen[plain] {
			t.Fatal("tokens must be unique")
		}
		seen[plain] = true
	}
}

func TestValidTokenAndFingerprint(t *testing.T) {
	plain, _ := NewToken(PrefixDevice)
	bad := []string{
		"", "ovp_dev_", plain[:len(plain)-1], plain + "A",
		strings.Replace(plain, PrefixDevice, PrefixEnroll, 1),
		PrefixDevice + strings.Repeat("!", 43),
	}
	for _, s := range bad {
		if validToken(s, PrefixDevice) {
			t.Errorf("validToken(%q) = true", s)
		}
	}
	fp := strings.Repeat("0123456789abcdef", 4)
	if !validFingerprint(fp) {
		t.Error("valid fingerprint rejected")
	}
	for _, s := range []string{"", fp[:63], fp + "0", strings.ToUpper(fp), strings.Repeat("g", 64)} {
		if validFingerprint(s) {
			t.Errorf("validFingerprint(%q) = true", s)
		}
	}
}
```

`hub/ingest/limiter_test.go`：

```go
package ingest

import (
	"testing"
	"time"
)

var limBase = time.UnixMilli(1_800_000_000_000)

func strictLimits() limits {
	l := defaultLimits()
	l.reportBurst = 2
	return l
}

func TestReportBucketRefillsTwoPerSecond(t *testing.T) {
	m := newLimiter(strictLimits(), limBase)
	steps := []struct {
		at   time.Duration
		want bool
	}{
		{0, true}, {0, true}, {0, false},
		{499 * time.Millisecond, false},
		{500 * time.Millisecond, true}, {500 * time.Millisecond, false},
		{1500 * time.Millisecond, true}, {1500 * time.Millisecond, true}, {1500 * time.Millisecond, false},
		{time.Hour, true}, {time.Hour, true}, {time.Hour, false}, // the bucket never exceeds its burst
	}
	for i, s := range steps {
		if ok, _ := m.allow(kindReport, limBase.Add(s.at)); ok != s.want {
			t.Fatalf("step %d at %v: allow = %v, want %v", i, s.at, ok, s.want)
		}
	}
}

func TestDefaultReportBurstFitsABackfill(t *testing.T) {
	m := newLimiter(defaultLimits(), limBase)
	for i := 0; i < 600; i++ {
		if ok, _ := m.allow(kindReport, limBase); !ok {
			t.Fatalf("frame %d of a 600-frame backfill was rejected", i)
		}
	}
	if ok, _ := m.allow(kindReport, limBase); ok {
		t.Fatal("the 601st frame in the same instant must be rejected")
	}
}

func TestHardwareAndNetInfoPerMinute(t *testing.T) {
	m := newLimiter(defaultLimits(), limBase)
	count := func(k frameKind, at time.Duration, n int) int {
		ok := 0
		for i := 0; i < n; i++ {
			if a, _ := m.allow(k, limBase.Add(at)); a {
				ok++
			}
		}
		return ok
	}
	if n := count(kindHardware, 0, 5); n != 2 {
		t.Fatalf("hardware burst = %d, want 2", n)
	}
	if n := count(kindNetInfo, 0, 10); n != 4 {
		t.Fatalf("netinfo burst = %d, want 4", n)
	}
	if n := count(kindHardware, 30*time.Second, 5); n != 1 {
		t.Fatalf("hardware after 30s = %d, want 1", n)
	}
	if n := count(kindNetInfo, 30*time.Second, 5); n != 2 {
		t.Fatalf("netinfo after 30s = %d, want 2", n)
	}
	if n := count(kindReport, 30*time.Second, 1); n != 1 {
		t.Fatal("the kinds must not share a bucket")
	}
}

func TestKickAfterThirtySecondsOfContinuousOverLimit(t *testing.T) {
	l := defaultLimits()
	l.hardwareBurst = 0 // every hardware frame is over the limit
	m := newLimiter(l, limBase)
	for sec := 0; sec < 30; sec++ {
		ok, kick := m.allow(kindHardware, limBase.Add(time.Duration(sec)*time.Second))
		if ok || kick {
			t.Fatalf("second %d: ok=%v kick=%v", sec, ok, kick)
		}
	}
	if _, kick := m.allow(kindHardware, limBase.Add(30*time.Second)); !kick {
		t.Fatal("30 s of continuous over-limit frames must kick")
	}
}

func TestQuietGapStartsANewStreak(t *testing.T) {
	l := defaultLimits()
	l.hardwareBurst = 0
	m := newLimiter(l, limBase)
	m.allow(kindHardware, limBase)
	// More than 5 s without an over-limit frame: the streak restarts at 10 s.
	for sec := 10; sec < 40; sec += 2 {
		if _, kick := m.allow(kindHardware, limBase.Add(time.Duration(sec)*time.Second)); kick {
			t.Fatalf("kicked at %d s although the streak only began at 10 s", sec)
		}
	}
	if _, kick := m.allow(kindHardware, limBase.Add(40*time.Second)); !kick {
		t.Fatal("the streak that began at 10 s must kick at 40 s")
	}
}
```

- [ ] **Step 2: 运行测试，确认失败**

Run: `go test ./hub/ingest/`
Expected: 编译失败，输出包含 `undefined: NewToken`。

- [ ] **Step 3: 实现 `hub/ingest/token.go`**

```go
// Package ingest accepts agent connections on /ws/agent, authenticates them
// and feeds their reports into the store.
package ingest

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strings"
)

const (
	PrefixDevice = "ovp_dev_"
	PrefixEnroll = "ovp_enr_"
	PrefixAPI    = "ovp_pat_"

	tokenBodyLen = 43 // 32 random bytes in unpadded base64url
)

// NewToken returns a fresh random token with the given prefix and its hash.
// Only the hash is ever stored.
func NewToken(prefix string) (plain string, hash string) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic("ingest: crypto/rand failed: " + err.Error())
	}
	plain = prefix + base64.RawURLEncoding.EncodeToString(b)
	return plain, HashToken(plain)
}

// HashToken returns the hex SHA-256 of a token.
func HashToken(plain string) string {
	sum := sha256.Sum256([]byte(plain))
	return hex.EncodeToString(sum[:])
}

func validToken(s, prefix string) bool {
	body, ok := strings.CutPrefix(s, prefix)
	if !ok || len(body) != tokenBodyLen {
		return false
	}
	for i := 0; i < len(body); i++ {
		c := body[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '-', c == '_':
		default:
			return false
		}
	}
	return true
}

func validFingerprint(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
```

- [ ] **Step 4: 实现 `hub/ingest/limiter.go`**

```go
package ingest

import "time"

type frameKind int

const (
	kindReport frameKind = iota
	kindHardware
	kindNetInfo
	numKinds
)

// limits configures the per-connection rate limits.
type limits struct {
	reportEvery   time.Duration // one Report token is added this often
	reportBurst   int
	hardwareEvery time.Duration
	hardwareBurst int
	netInfoEvery  time.Duration
	netInfoBurst  int
	grace         time.Duration // continuous over-limit time before the peer is kicked
	quiet         time.Duration // a pause this long between rejected frames ends a streak
}

func defaultLimits() limits {
	return limits{
		reportEvery: 500 * time.Millisecond, reportBurst: 600, // 2 per second; burst fits a reconnect backfill
		hardwareEvery: 30 * time.Second, hardwareBurst: 2, // 2 per minute
		netInfoEvery: 15 * time.Second, netInfoBurst: 4, // 4 per minute
		grace: 30 * time.Second,
		quiet: 5 * time.Second,
	}
}

// bucket is a token bucket with integer arithmetic.
type bucket struct {
	tokens, burst int
	every         time.Duration
	last          time.Time // up to when refills have been credited
}

func (b *bucket) allow(now time.Time) bool {
	if el := now.Sub(b.last); el >= b.every {
		n := int(el / b.every)
		if n >= b.burst-b.tokens {
			b.tokens, b.last = b.burst, now
		} else {
			b.tokens += n
			b.last = b.last.Add(time.Duration(n) * b.every)
		}
	}
	if b.tokens <= 0 {
		return false
	}
	b.tokens--
	return true
}

// limiter holds the buckets of one connection. It is used by the
// connection's read loop only and needs no locking.
type limiter struct {
	l         limits
	buckets   [numKinds]bucket
	firstOver time.Time // start of the current over-limit streak
	lastOver  time.Time // most recent rejected frame
}

func newLimiter(l limits, now time.Time) *limiter {
	m := &limiter{l: l}
	m.buckets[kindReport] = bucket{tokens: l.reportBurst, burst: l.reportBurst, every: l.reportEvery, last: now}
	m.buckets[kindHardware] = bucket{tokens: l.hardwareBurst, burst: l.hardwareBurst, every: l.hardwareEvery, last: now}
	m.buckets[kindNetInfo] = bucket{tokens: l.netInfoBurst, burst: l.netInfoBurst, every: l.netInfoEvery, last: now}
	return m
}

// allow reports whether a frame of kind k may be processed now. kick is true
// once frames have been rejected continuously for the grace period.
func (m *limiter) allow(k frameKind, now time.Time) (ok bool, kick bool) {
	if m.buckets[k].allow(now) {
		return true, false
	}
	if m.lastOver.IsZero() || now.Sub(m.lastOver) > m.l.quiet {
		m.firstOver = now
	}
	m.lastOver = now
	return false, now.Sub(m.firstOver) >= m.l.grace
}
```

- [ ] **Step 5: 运行测试，确认通过**

Run: `go test ./hub/ingest/`
Expected: `ok  	github.com/tsix2019/omniviewplus/hub/ingest`

- [ ] **Step 6: 提交**

```bash
git add hub/ingest
git commit -m "feat(hub): add token helpers and per-connection rate limiter"
```

---

### Task 12: 采集端接入：握手、认证、会话注册表（`hub/ingest`）

**Files:**
- Create: `hub/ingest/hub.go`
- Create: `hub/ingest/session.go`
- Create: `hub/ingest/frames.go`（本任务只放空的 `handle`，Task 13 整个替换）
- Test: `hub/ingest/hub_test.go`

**Interfaces:**
- Consumes：
  - 本包 Task 11：`NewToken(prefix) (plain, hash string)`、`HashToken(plain) string`、`PrefixDevice`、`PrefixEnroll`、`validToken(s, prefix) bool`、`validFingerprint(s) bool`、`type limits`、`defaultLimits() limits`、`newLimiter(l limits, now time.Time) *limiter`。
  - `hub/store`：`DeviceByTokenHash(ctx, hash) (*store.Device, error)`、`EnrollTokenUsable(ctx, enrollHash) error`、`EnrollDevice(ctx, store.EnrollParams{EnrollHash, Fingerprint, Name, NewTokenHash}) (store.EnrollResult{DeviceID, Created}, error)`、`UpdateDeviceHello(ctx, id, *ovpv1.Hello, ip) error`、`ListProbes(ctx, deviceID) ([]store.Probe, error)`（`Probe{ID, Kind, Target, IntervalSec, TimeoutSec, Expect, ExpectStatus, Enabled}`）；错误值 `store.ErrNotFound`、`store.ErrEnrollExpired`、`store.ErrEnrollExhausted`；测试里还用 `store.Open`、`CreateDevice`、`GetDevice`、`Write`、`Reader`。
  - `proto/validate`：`validate.Hello(*ovpv1.Hello) error`、`validate.MaxFrameBytes`。
  - `proto/ovp/v1`（包名 `ovpv1`，计划 1 手写的 `consts.go`）：`Subprotocol = "ovp.v1"`、`ProtocolVersion = 1`、关闭码 `CloseProtocol = 4001`、`CloseBadToken = 4003`、`CloseReplaced = 4008`、`CloseRateLimited = 4029`（无类型整数常量）、`PingInterval = 25 * time.Second`、`PingTimeout = 10 * time.Second`、`HeaderEnroll = "X-OVP-Enroll"`、`HeaderFingerprint = "X-OVP-Fingerprint"`。
  - `github.com/coder/websocket`、`google.golang.org/protobuf/proto`（用法见计划开头「已核实的第三方 API」）。
- Produces（除标注「新增」的以外都是规格第 19 节的签名）：

```go
type Options struct {
    Store          *store.Store
    Clock          clock.Clock
    ReportInterval time.Duration
    HubVersion     string
    OnReport       func(deviceID int64, tsMS int64, samples []*ovpv1.Sample)
    OnProbe        func(deviceID int64, r *ovpv1.ProbeResult)
    OnStatus       func(deviceID int64, online bool)
}
type Hub struct{ /* … */ }
func New(o Options) *Hub
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request)
func (h *Hub) Online(deviceID int64) bool
func (h *Hub) PushConfig(deviceID int64)
func (h *Hub) Boost(deviceID int64)                                // 发一次 SetRate{1, 90}
func (h *Hub) RefreshHardware(deviceID int64) bool                 // 在线且发送成功返回 true
func (h *Hub) SendUpgrade(deviceID int64, u *ovpv1.Upgrade) bool
func (h *Hub) Disconnect(deviceID int64, code int)
func (h *Hub) OnUpgradeResult(fn func(deviceID int64, r *ovpv1.UpgradeResult))

// 新增
func (h *Hub) Close()   // 关停：以 1001 关闭所有会话并拒绝新连接；可重复调用

// 包内（Task 13 使用）
// Hub 的字段：o Options、log *slog.Logger、lim limits、mu sync.Mutex（保护 onUpgrade）、
//            onUpgrade func(int64, *ovpv1.UpgradeResult)、frameDone func()（测试钩子，每处理完一帧调用一次）
// session 的字段：hub *Hub、deviceID int64、ctx context.Context、lim *limiter
// func (s *session) knownProbe(id int64) bool     // 该探测是否在最近一次下发给这个会话的 Config 里
// frames.go 必须提供：func (s *session) handle(now time.Time, m *ovpv1.AgentMessage) (code int, reason string)
//   返回非 0 的 code 表示读循环应以该关闭码断开连接。

// 测试辅助（hub_test.go，Task 13 的测试也用）：见 Step 1 里的 env 及其方法。
```

连接流程（规格 6、6.2）：

1. 从请求头取凭据。`Authorization: Bearer ovp_dev_…` 查 `devices.token_hash`；否则 `X-OVP-Enroll` + `X-OVP-Fingerprint`（指纹转小写后校验）做注册令牌预检。查库出错回 HTTP 503。
2. 无论凭据是否有效都先完成 WebSocket 升级（HTTP 状态码带不了关闭码），子协议必须协商为 `ovp.v1`（否则 1008），单帧上限 `validate.MaxFrameBytes`。凭据无效 → 关闭码 4003。
3. 10 秒内读到第一帧，必须是 `Hello` 且通过 `validate.Hello`（否则 1008）；`protocol` 为 0 也按非法处理；`protocol > 1` → 4001。
4. 注册令牌路径：生成新的设备令牌，调用 `EnrollDevice`（显示名依次取 `name_hint`、`hostname`、`device-<指纹前 8 位>`）。令牌不存在/过期/次数用尽 → 4003。**每次**用注册令牌认证成功都会在 `Welcome.issued_token` 下发新令牌（已登记的指纹是轮换令牌），见「规格澄清」第 1 条。
5. `UpdateDeviceHello`（IP 取 `r.RemoteAddr` 的主机部分；受信代理的换算由 `ovp-hub` 的中间件在外层完成）。
6. 登记会话：同一设备已有会话时，旧会话以 4008 关闭，不触发 `OnStatus`；否则 `OnStatus(id, true)`。会话结束且仍是登记的那个时 `OnStatus(id, false)`。
7. 发 `Welcome`，再发 `Config`（基础间隔 + 该设备**启用的**探测）。
8. 心跳：每 25 秒（`Clock.NewTicker`）发一次 WebSocket Ping，10 秒收不到 Pong 就断开。

- [ ] **Step 1: 写失败的测试**

`hub/ingest/hub_test.go`：

```go
package ingest

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

// t0 is 2027-01-15T08:00:00Z.
const t0 = int64(1_800_000_000_000)

const ioTimeout = 10 * time.Second // upper bound for network waits, not a sleep

type statusEvent struct {
	id     int64
	online bool
}

type reportEvent struct {
	id, ts  int64
	samples []*ovpv1.Sample
}

type probeEvent struct {
	id int64
	r  *ovpv1.ProbeResult
}

type env struct {
	st      *store.Store
	clk     *clock.Fake
	hub     *Hub
	url     string
	status  chan statusEvent
	reports chan reportEvent
	probes  chan probeEvent
	frames  chan struct{}
}

func newEnv(t *testing.T) *env {
	t.Helper()
	clk := clock.NewFake(time.UnixMilli(t0))
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "ovp.db"), clk)
	if err != nil {
		t.Fatal(err)
	}
	e := &env{
		st: st, clk: clk,
		status:  make(chan statusEvent, 64),
		reports: make(chan reportEvent, 1024),
		probes:  make(chan probeEvent, 1024),
		frames:  make(chan struct{}, 4096),
	}
	e.hub = New(Options{
		Store: st, Clock: clk, ReportInterval: 30 * time.Second, HubVersion: "0.1.0-test",
		OnReport: func(id, ts int64, s []*ovpv1.Sample) { e.reports <- reportEvent{id, ts, s} },
		OnProbe:  func(id int64, r *ovpv1.ProbeResult) { e.probes <- probeEvent{id, r} },
		OnStatus: func(id int64, online bool) { e.status <- statusEvent{id, online} },
	})
	e.hub.frameDone = func() { e.frames <- struct{}{} }
	srv := httptest.NewServer(e.hub)
	e.url = "ws" + strings.TrimPrefix(srv.URL, "http")
	t.Cleanup(func() {
		e.hub.Close()
		srv.Close()
		st.Close()
	})
	return e
}

func (e *env) exec(t *testing.T, q string, args ...any) {
	t.Helper()
	err := e.st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(q, args...)
		return err
	})
	if err != nil {
		t.Fatalf("exec %q: %v", q, err)
	}
}

func (e *env) count(t *testing.T, q string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := e.st.Reader().QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatalf("query %q: %v", q, err)
	}
	return n
}

func (e *env) addDevice(t *testing.T, name string) (int64, string) {
	t.Helper()
	plain, hash := NewToken(PrefixDevice)
	id, err := e.st.CreateDevice(context.Background(), name, "", hash, "")
	if err != nil {
		t.Fatal(err)
	}
	return id, plain
}

// addEnrollToken inserts an enroll token; expiresAt may be nil.
func (e *env) addEnrollToken(t *testing.T, group string, maxUses int, expiresAt any) string {
	t.Helper()
	plain, hash := NewToken(PrefixEnroll)
	e.exec(t, `INSERT INTO enroll_tokens(name, token_hash, grp, expires_at, max_uses, created_at) VALUES('test', ?, ?, ?, ?, ?)`,
		hash, group, expiresAt, maxUses, t0)
	return plain
}

func (e *env) addProbe(t *testing.T, dev int64, name, kind string, enabled bool) int64 {
	t.Helper()
	e.exec(t, `INSERT INTO probes(device_id, name, kind, target, interval_sec, timeout_sec, expect, expect_status, enabled, created_at)
		VALUES(?, ?, ?, 'localhost:80', 30, 5, 'ok', 204, ?, ?)`, dev, name, kind, enabled, t0)
	return e.count(t, `SELECT id FROM probes WHERE name = ?`, name)
}

func bearer(token string) http.Header {
	h := http.Header{}
	h.Set("Authorization", "Bearer "+token)
	return h
}

func enrollHeader(token, fp string) http.Header {
	h := http.Header{}
	h.Set(ovpv1.HeaderEnroll, token)
	h.Set(ovpv1.HeaderFingerprint, fp)
	return h
}

func fingerprint(seed string) string {
	sum := sha256.Sum256([]byte(seed))
	return hex.EncodeToString(sum[:])
}

func helloMsg() *ovpv1.AgentMessage {
	return &ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_Hello{Hello: &ovpv1.Hello{
		Protocol: 1, AgentVersion: "0.1.0", InstallType: "binary", Hostname: "web-1",
		Os: "linux", Arch: "amd64", Platform: "ubuntu 24.04", Kernel: "6.8.0",
	}}}
}

func (e *env) dialWith(t *testing.T, hdr http.Header, subprotocols []string) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), ioTimeout)
	defer cancel()
	c, _, err := websocket.Dial(ctx, e.url, &websocket.DialOptions{HTTPHeader: hdr, Subprotocols: subprotocols})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { c.CloseNow() })
	return c
}

func (e *env) dial(t *testing.T, hdr http.Header) *websocket.Conn {
	t.Helper()
	return e.dialWith(t, hdr, []string{ovpv1.Subprotocol})
}

func send(t *testing.T, c *websocket.Conn, m *ovpv1.AgentMessage) {
	t.Helper()
	data, err := proto.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), ioTimeout)
	defer cancel()
	if err := c.Write(ctx, websocket.MessageBinary, data); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func recv(t *testing.T, c *websocket.Conn) *ovpv1.HubMessage {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), ioTimeout)
	defer cancel()
	_, data, err := c.Read(ctx)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	var m ovpv1.HubMessage
	if err := proto.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	return &m
}

// wantClose reads until the connection ends and checks the close code.
func wantClose(t *testing.T, c *websocket.Conn, code int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), ioTimeout)
	defer cancel()
	for {
		_, _, err := c.Read(ctx)
		if err == nil {
			continue
		}
		if got := int(websocket.CloseStatus(err)); got != code {
			t.Fatalf("close status = %d (%v), want %d", got, err, code)
		}
		return
	}
}

// connect performs the full handshake and returns Welcome and the first Config.
func (e *env) connect(t *testing.T, hdr http.Header, hello *ovpv1.AgentMessage) (*websocket.Conn, *ovpv1.Welcome, *ovpv1.Config) {
	t.Helper()
	c := e.dial(t, hdr)
	send(t, c, hello)
	w := recv(t, c).GetWelcome()
	if w == nil {
		t.Fatal("first hub message must be Welcome")
	}
	cfg := recv(t, c).GetConfig()
	if cfg == nil {
		t.Fatal("second hub message must be Config")
	}
	return c, w, cfg
}

func (e *env) waitStatus(t *testing.T) statusEvent {
	t.Helper()
	select {
	case s := <-e.status:
		return s
	case <-time.After(ioTimeout):
		t.Fatal("no OnStatus callback")
		return statusEvent{}
	}
}

func (e *env) waitFrames(t *testing.T, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		select {
		case <-e.frames:
		case <-time.After(ioTimeout):
			t.Fatalf("hub handled only %d of %d frames", i, n)
		}
	}
}

func TestDeviceTokenHandshake(t *testing.T) {
	e := newEnv(t)
	id, tok := e.addDevice(t, "web-1")
	c, w, cfg := e.connect(t, bearer(tok), helloMsg())
	if w.GetDeviceId() != id || w.GetIssuedToken() != "" || w.GetHubVersion() != "0.1.0-test" {
		t.Fatalf("welcome = %+v", w)
	}
	if cfg.GetIntervalSec() != 30 || len(cfg.GetProbes()) != 0 {
		t.Fatalf("config = %+v", cfg)
	}
	if s := e.waitStatus(t); s != (statusEvent{id, true}) {
		t.Fatalf("status = %+v", s)
	}
	if !e.hub.Online(id) {
		t.Fatal("Online = false after the handshake")
	}
	d, err := e.st.GetDevice(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if d.Hostname != "web-1" || d.AgentVersion != "0.1.0" || d.Platform != "ubuntu 24.04" || d.LastIP != "127.0.0.1" || d.LastSeen != t0 {
		t.Fatalf("device after hello = %+v", d)
	}

	c.Close(websocket.StatusNormalClosure, "")
	if s := e.waitStatus(t); s != (statusEvent{id, false}) {
		t.Fatalf("status = %+v", s)
	}
	if e.hub.Online(id) {
		t.Fatal("Online = true after disconnect")
	}
}

func TestInvalidCredentialsClose4003(t *testing.T) {
	e := newEnv(t)
	_, devTok := e.addDevice(t, "web-1")
	unknownDev, _ := NewToken(PrefixDevice)
	unknownEnr, _ := NewToken(PrefixEnroll)
	enr := e.addEnrollToken(t, "", 0, nil)
	expired := e.addEnrollToken(t, "", 0, t0-1)
	fp := fingerprint("m1")
	cases := map[string]http.Header{
		"no credentials":          {},
		"unknown device token":    bearer(unknownDev),
		"malformed device token":  bearer("ovp_dev_short"),
		"wrong scheme":            {"Authorization": {devTok}},
		"unknown enroll token":    enrollHeader(unknownEnr, fp),
		"expired enroll token":    enrollHeader(expired, fp),
		"bad fingerprint":         enrollHeader(enr, "not-a-fingerprint"),
		"missing fingerprint":     {"X-Ovp-Enroll": {enr}},
		"device token as enroll":  enrollHeader(devTok, fp),
	}
	for name, hdr := range cases {
		t.Run(name, func(t *testing.T) {
			wantClose(t, e.dial(t, hdr), ovpv1.CloseBadToken)
		})
	}
	if n := e.count(t, `SELECT COUNT(*) FROM devices`); n != 1 {
		t.Fatalf("devices = %d; rejected connections must not create devices", n)
	}
}

func TestSubprotocolAndHelloAreRequired(t *testing.T) {
	e := newEnv(t)
	_, tok := e.addDevice(t, "web-1")

	wantClose(t, e.dialWith(t, bearer(tok), nil), int(websocket.StatusPolicyViolation))

	c := e.dial(t, bearer(tok))
	send(t, c, &ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_Report{Report: &ovpv1.Report{}}})
	wantClose(t, c, int(websocket.StatusPolicyViolation))

	c = e.dial(t, bearer(tok))
	h := helloMsg()
	h.GetHello().Protocol = 0
	send(t, c, h)
	wantClose(t, c, int(websocket.StatusPolicyViolation))

	c = e.dial(t, bearer(tok))
	h = helloMsg()
	h.GetHello().Protocol = 2
	send(t, c, h)
	wantClose(t, c, ovpv1.CloseProtocol)

	select {
	case s := <-e.status:
		t.Fatalf("no session was established, but OnStatus fired: %+v", s)
	default:
	}
}

func TestEnrollCreatesDeviceAndIssuesToken(t *testing.T) {
	e := newEnv(t)
	enr := e.addEnrollToken(t, "lab", 0, nil)
	fp := fingerprint("machine-1")
	h := helloMsg()
	h.GetHello().NameHint = "edge-box"

	c1, w1, _ := e.connect(t, enrollHeader(enr, strings.ToUpper(fp)), h)
	if !validToken(w1.GetIssuedToken(), PrefixDevice) {
		t.Fatalf("issued token %q", w1.GetIssuedToken())
	}
	d, err := e.st.GetDevice(context.Background(), w1.GetDeviceId())
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != "edge-box" || d.Group != "lab" || d.Fingerprint != fp {
		t.Fatalf("enrolled device = %+v", d)
	}
	if n := e.count(t, `SELECT uses FROM enroll_tokens`); n != 1 {
		t.Fatalf("uses = %d, want 1", n)
	}
	if s := e.waitStatus(t); s != (statusEvent{d.ID, true}) {
		t.Fatalf("status = %+v", s)
	}

	// The agent stores the token and uses it from now on. The new
	// connection replaces the old one, which is closed with 4008.
	_, w2, _ := e.connect(t, bearer(w1.GetIssuedToken()), helloMsg())
	if w2.GetDeviceId() != d.ID || w2.GetIssuedToken() != "" {
		t.Fatalf("second welcome = %+v", w2)
	}
	wantClose(t, c1, ovpv1.CloseReplaced)
	select {
	case s := <-e.status:
		t.Fatalf("a replaced connection must not change the status, got %+v", s)
	default:
	}
	if !e.hub.Online(d.ID) {
		t.Fatal("device must stay online across the replacement")
	}
}

func TestEnrollSameMachineKeepsDevice(t *testing.T) {
	e := newEnv(t)
	enr := e.addEnrollToken(t, "", 0, nil)
	fp := fingerprint("machine-1")

	c1, w1, _ := e.connect(t, enrollHeader(enr, fp), helloMsg())
	_, w2, _ := e.connect(t, enrollHeader(enr, fp), helloMsg())
	if w2.GetDeviceId() != w1.GetDeviceId() {
		t.Fatalf("same fingerprint produced devices %d and %d", w1.GetDeviceId(), w2.GetDeviceId())
	}
	if w2.GetIssuedToken() == "" || w2.GetIssuedToken() == w1.GetIssuedToken() {
		t.Fatal("re-enrolling must issue a fresh token")
	}
	wantClose(t, c1, ovpv1.CloseReplaced)
	wantClose(t, e.dial(t, bearer(w1.GetIssuedToken())), ovpv1.CloseBadToken)
	if n := e.count(t, `SELECT uses FROM enroll_tokens`); n != 1 {
		t.Fatalf("uses = %d, want 1 (the same machine does not consume a use)", n)
	}

	_, w3, _ := e.connect(t, enrollHeader(enr, fingerprint("machine-2")), helloMsg())
	if w3.GetDeviceId() == w1.GetDeviceId() {
		t.Fatal("a different machine must become a different device")
	}
	if n := e.count(t, `SELECT COUNT(*) FROM devices`); n != 2 {
		t.Fatalf("devices = %d, want 2", n)
	}
	d, _ := e.st.GetDevice(context.Background(), w3.GetDeviceId())
	if d.Name != "web-1" {
		t.Fatalf("without a name hint the hostname is used, got %q", d.Name)
	}
}

func TestEnrollMaxUses(t *testing.T) {
	e := newEnv(t)
	enr := e.addEnrollToken(t, "", 1, nil)
	e.connect(t, enrollHeader(enr, fingerprint("machine-1")), helloMsg())

	c := e.dial(t, enrollHeader(enr, fingerprint("machine-2")))
	send(t, c, helloMsg())
	wantClose(t, c, ovpv1.CloseBadToken)
	if n := e.count(t, `SELECT COUNT(*) FROM devices`); n != 1 {
		t.Fatalf("devices = %d, want 1", n)
	}
}

func TestConfigCarriesEnabledProbesAndPushConfig(t *testing.T) {
	e := newEnv(t)
	id, tok := e.addDevice(t, "web-1")
	p1 := e.addProbe(t, id, "p1", "http", true)
	e.addProbe(t, id, "p2", "tcp", false)

	c, _, cfg := e.connect(t, bearer(tok), helloMsg())
	if len(cfg.GetProbes()) != 1 {
		t.Fatalf("config probes = %+v, want only the enabled one", cfg.GetProbes())
	}
	p := cfg.GetProbes()[0]
	if p.GetId() != p1 || p.GetKind() != "http" || p.GetTarget() != "localhost:80" || p.GetIntervalSec() != 30 ||
		p.GetTimeoutSec() != 5 || p.GetExpect() != "ok" || p.GetExpectStatus() != 204 {
		t.Fatalf("probe spec = %+v", p)
	}

	p3 := e.addProbe(t, id, "p3", "process", true)
	e.hub.PushConfig(id)
	cfg = recv(t, c).GetConfig()
	if cfg == nil || len(cfg.GetProbes()) != 2 || cfg.GetProbes()[1].GetId() != p3 {
		t.Fatalf("pushed config = %+v", cfg)
	}
	e.hub.PushConfig(999) // offline device: no-op
}

func TestControlMessages(t *testing.T) {
	e := newEnv(t)
	id, tok := e.addDevice(t, "web-1")
	c, _, _ := e.connect(t, bearer(tok), helloMsg())
	e.waitStatus(t)

	e.hub.Boost(id)
	if r := recv(t, c).GetSetRate(); r == nil || r.GetIntervalSec() != 1 || r.GetTtlSec() != 90 {
		t.Fatalf("Boost sent %+v", r)
	}
	if !e.hub.RefreshHardware(id) {
		t.Fatal("RefreshHardware = false for an online device")
	}
	if recv(t, c).GetRefreshHardware() == nil {
		t.Fatal("RefreshHardware frame missing")
	}
	up := &ovpv1.Upgrade{Version: "0.2.0", Url: "https://hub/dl/ovp-agent_0.2.0_linux_amd64.tar.gz", Sha256: "abc", Size: 5}
	if !e.hub.SendUpgrade(id, up) {
		t.Fatal("SendUpgrade = false for an online device")
	}
	if got := recv(t, c).GetUpgrade(); got == nil || got.GetVersion() != "0.2.0" || got.GetUrl() != up.Url || got.GetSha256() != "abc" || got.GetSize() != 5 {
		t.Fatalf("Upgrade frame = %+v", got)
	}

	e.hub.Boost(999)
	if e.hub.RefreshHardware(999) || e.hub.SendUpgrade(999, up) {
		t.Fatal("control messages to an offline device must report false")
	}

	e.hub.Disconnect(id, ovpv1.CloseBadToken)
	wantClose(t, c, ovpv1.CloseBadToken)
	if s := e.waitStatus(t); s != (statusEvent{id, false}) {
		t.Fatalf("status = %+v", s)
	}
}

func TestHubCloseDisconnectsAgents(t *testing.T) {
	e := newEnv(t)
	_, tok := e.addDevice(t, "web-1")
	c, _, _ := e.connect(t, bearer(tok), helloMsg())

	got := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), ioTimeout)
		defer cancel()
		_, _, err := c.Read(ctx)
		got <- err
	}()
	e.hub.Close()
	if err := <-got; websocket.CloseStatus(err) != websocket.StatusGoingAway {
		t.Fatalf("agent saw %v, want close 1001", err)
	}
	// After Close new connections are turned away.
	c2 := e.dial(t, bearer(tok))
	send(t, c2, helloMsg())
	wantClose(t, c2, int(websocket.StatusGoingAway))
}
```

- [ ] **Step 2: 运行测试，确认失败**

Run: `go test ./hub/ingest/`
Expected: 编译失败，输出包含 `undefined: New`。

- [ ] **Step 3: 写 `hub/ingest/frames.go` 的空实现**

Task 13 会整个替换这个文件。

```go
package ingest

import (
	"time"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

// handle processes one frame from the agent. A non-zero code asks the read
// loop to close the connection with that code and reason.
func (s *session) handle(now time.Time, m *ovpv1.AgentMessage) (code int, reason string) {
	return 0, ""
}
```

- [ ] **Step 4: 实现 `hub/ingest/session.go`**

```go
package ingest

import (
	"context"
	"sync"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

// session is one authenticated agent connection.
type session struct {
	hub      *Hub
	deviceID int64
	conn     *websocket.Conn
	ctx      context.Context
	lim      *limiter // read loop only

	pmu      sync.Mutex
	probeIDs map[int64]struct{} // probes in the last Config sent on this connection
}

// send writes one message. It is safe for concurrent use.
func (s *session) send(m *ovpv1.HubMessage) bool {
	data, err := proto.Marshal(m)
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(s.ctx, writeTimeout)
	defer cancel()
	return s.conn.Write(ctx, websocket.MessageBinary, data) == nil
}

// close starts a close handshake without blocking the caller. The read loop
// ends as soon as the peer answers or the connection drops.
func (s *session) close(code int, reason string) {
	go s.conn.Close(websocket.StatusCode(code), reason)
}

func (s *session) setProbes(ids []int64) {
	m := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		m[id] = struct{}{}
	}
	s.pmu.Lock()
	s.probeIDs = m
	s.pmu.Unlock()
}

// knownProbe reports whether a probe was part of the last Config sent to
// this agent. Results for other probe ids are ignored.
func (s *session) knownProbe(id int64) bool {
	s.pmu.Lock()
	defer s.pmu.Unlock()
	_, ok := s.probeIDs[id]
	return ok
}

// pingLoop sends a WebSocket ping every ovpv1.PingInterval and drops the
// connection when no pong arrives within ovpv1.PingTimeout.
func (s *session) pingLoop() {
	t := s.hub.o.Clock.NewTicker(ovpv1.PingInterval)
	defer t.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-t.C():
			ctx, cancel := context.WithTimeout(s.ctx, ovpv1.PingTimeout)
			err := s.conn.Ping(ctx)
			cancel()
			if err != nil {
				s.conn.CloseNow()
				return
			}
		}
	}
}

// readLoop handles frames until the connection ends.
func (s *session) readLoop() {
	for {
		typ, data, err := s.conn.Read(s.ctx)
		if err != nil {
			return
		}
		if typ != websocket.MessageBinary {
			s.conn.Close(websocket.StatusUnsupportedData, "binary frames only")
			return
		}
		var m ovpv1.AgentMessage
		if err := proto.Unmarshal(data, &m); err != nil {
			s.conn.Close(websocket.StatusPolicyViolation, "malformed frame")
			return
		}
		code, reason := s.handle(s.hub.o.Clock.Now(), &m)
		if s.hub.frameDone != nil {
			s.hub.frameDone()
		}
		if code != 0 {
			s.conn.Close(websocket.StatusCode(code), reason)
			return
		}
	}
}
```

`writeTimeout` 定义在下一步的 `hub.go` 里；心跳间隔和关闭码用计划 1 的 `ovpv1` 常量。

- [ ] **Step 5: 实现 `hub/ingest/hub.go`**

```go
package ingest

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

const (
	// Network deadlines. These bound I/O waits and deliberately use real
	// time (as does ovpv1.PingTimeout); scheduling (ping interval, rate
	// limits, timestamps) uses the injected clock.
	helloTimeout = 10 * time.Second
	writeTimeout = 10 * time.Second

	maxAgeMS = 3_600_000 // reports older than one hour are dropped
)

type Options struct {
	Store          *store.Store
	Clock          clock.Clock
	ReportInterval time.Duration
	HubVersion     string
	OnReport       func(deviceID int64, tsMS int64, samples []*ovpv1.Sample)
	OnProbe        func(deviceID int64, r *ovpv1.ProbeResult)
	OnStatus       func(deviceID int64, online bool)
}

// Hub accepts agent connections and keeps the registry of live sessions.
type Hub struct {
	o   Options
	log *slog.Logger
	lim limits

	statusMu sync.Mutex // held across a registry change and its OnStatus call
	mu       sync.Mutex
	sessions map[int64]*session
	closed   bool
	onUpgrade func(deviceID int64, r *ovpv1.UpgradeResult)

	frameDone func() // test hook: called after each agent frame was handled
}

func New(o Options) *Hub {
	if o.Clock == nil {
		o.Clock = clock.Real()
	}
	if o.ReportInterval <= 0 {
		o.ReportInterval = 30 * time.Second
	}
	return &Hub{o: o, log: slog.Default(), lim: defaultLimits(), sessions: make(map[int64]*session)}
}

// credential is what the handshake headers proved.
type credential struct {
	ok          bool
	device      *store.Device // device-token auth
	enrollHash  string        // enroll-token auth
	fingerprint string
}

func (h *Hub) authenticate(r *http.Request) (credential, error) {
	ctx := r.Context()
	if auth := r.Header.Get("Authorization"); auth != "" {
		token, found := strings.CutPrefix(auth, "Bearer ")
		if !found || !validToken(token, PrefixDevice) {
			return credential{}, nil
		}
		d, err := h.o.Store.DeviceByTokenHash(ctx, HashToken(token))
		if errors.Is(err, store.ErrNotFound) {
			return credential{}, nil
		}
		if err != nil {
			return credential{}, err
		}
		return credential{ok: true, device: d}, nil
	}
	enroll := r.Header.Get(ovpv1.HeaderEnroll)
	fp := strings.ToLower(r.Header.Get(ovpv1.HeaderFingerprint))
	if !validToken(enroll, PrefixEnroll) || !validFingerprint(fp) {
		return credential{}, nil
	}
	hash := HashToken(enroll)
	err := h.o.Store.EnrollTokenUsable(ctx, hash)
	switch {
	case err == nil:
		return credential{ok: true, enrollHash: hash, fingerprint: fp}, nil
	case errors.Is(err, store.ErrNotFound), errors.Is(err, store.ErrEnrollExpired):
		return credential{}, nil
	default:
		return credential{}, err
	}
}

func remoteIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// ServeHTTP handles GET /ws/agent.
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	cred, err := h.authenticate(r)
	if err != nil {
		h.log.Error("ingest: credential lookup failed", "err", err)
		http.Error(w, "temporarily unavailable", http.StatusServiceUnavailable)
		return
	}
	// The upgrade happens even for bad credentials: only a WebSocket close
	// frame can carry the 4003 code the agent acts on.
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{ovpv1.Subprotocol}})
	if err != nil {
		return // Accept has already written the HTTP error
	}
	defer conn.CloseNow()
	conn.SetReadLimit(validate.MaxFrameBytes)
	if conn.Subprotocol() != ovpv1.Subprotocol {
		conn.Close(websocket.StatusPolicyViolation, "subprotocol ovp.v1 required")
		return
	}
	if !cred.ok {
		conn.Close(ovpv1.CloseBadToken, "invalid token")
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	hello, err := readHello(ctx, conn)
	if err != nil {
		conn.Close(websocket.StatusPolicyViolation, "valid hello expected")
		return
	}
	if hello.GetProtocol() > ovpv1.ProtocolVersion {
		conn.Close(ovpv1.CloseProtocol, "unsupported protocol version")
		return
	}

	deviceID, issued, err := h.resolveDevice(ctx, cred, hello)
	if err == nil {
		err = h.o.Store.UpdateDeviceHello(ctx, deviceID, hello, remoteIP(r))
	}
	switch {
	case err == nil:
	case errors.Is(err, store.ErrNotFound), errors.Is(err, store.ErrEnrollExpired), errors.Is(err, store.ErrEnrollExhausted):
		conn.Close(ovpv1.CloseBadToken, "invalid token")
		return
	default:
		h.log.Error("ingest: handshake failed", "err", err)
		conn.Close(websocket.StatusInternalError, "internal error")
		return
	}

	s := &session{hub: h, deviceID: deviceID, conn: conn, ctx: ctx, lim: newLimiter(h.lim, h.o.Clock.Now())}
	if !h.register(s) {
		conn.Close(websocket.StatusGoingAway, "hub shutting down")
		return
	}
	defer h.unregister(s)

	welcome := &ovpv1.Welcome{DeviceId: deviceID, IssuedToken: issued, HubVersion: h.o.HubVersion}
	if !s.send(&ovpv1.HubMessage{Body: &ovpv1.HubMessage_Welcome{Welcome: welcome}}) {
		return
	}
	if !h.sendConfig(s) {
		return
	}
	go s.pingLoop()
	s.readLoop()
}

// readHello reads and validates the first frame.
func readHello(ctx context.Context, conn *websocket.Conn) (*ovpv1.Hello, error) {
	rctx, cancel := context.WithTimeout(ctx, helloTimeout)
	defer cancel()
	typ, data, err := conn.Read(rctx)
	if err != nil {
		return nil, err
	}
	if typ != websocket.MessageBinary {
		return nil, errors.New("binary frame expected")
	}
	var m ovpv1.AgentMessage
	if err := proto.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	hello := m.GetHello()
	if hello == nil {
		return nil, errors.New("first frame must be hello")
	}
	if err := validate.Hello(hello); err != nil {
		return nil, err
	}
	if hello.GetProtocol() == 0 {
		return nil, errors.New("protocol version missing")
	}
	return hello, nil
}

// resolveDevice maps the credential to a device id. For enroll-token auth it
// creates the device (or re-binds a known fingerprint) and returns the new
// device token to hand out in Welcome.
func (h *Hub) resolveDevice(ctx context.Context, cred credential, hello *ovpv1.Hello) (deviceID int64, issued string, err error) {
	if cred.device != nil {
		return cred.device.ID, "", nil
	}
	plain, hash := NewToken(PrefixDevice)
	name := hello.GetNameHint()
	if name == "" {
		name = hello.GetHostname()
	}
	if name == "" {
		name = "device-" + cred.fingerprint[:8]
	}
	res, err := h.o.Store.EnrollDevice(ctx, store.EnrollParams{
		EnrollHash: cred.enrollHash, Fingerprint: cred.fingerprint, Name: name, NewTokenHash: hash,
	})
	if err != nil {
		return 0, "", err
	}
	return res.DeviceID, plain, nil
}

// register makes s the session of its device. A previous session is closed
// with 4008 and no status change is reported.
func (h *Hub) register(s *session) bool {
	h.statusMu.Lock()
	defer h.statusMu.Unlock()
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return false
	}
	old := h.sessions[s.deviceID]
	h.sessions[s.deviceID] = s
	h.mu.Unlock()
	if old != nil {
		old.close(ovpv1.CloseReplaced, "replaced by a new connection")
	} else if h.o.OnStatus != nil {
		h.o.OnStatus(s.deviceID, true)
	}
	return true
}

func (h *Hub) unregister(s *session) {
	h.statusMu.Lock()
	defer h.statusMu.Unlock()
	h.mu.Lock()
	current := h.sessions[s.deviceID] == s
	if current {
		delete(h.sessions, s.deviceID)
	}
	h.mu.Unlock()
	if current && h.o.OnStatus != nil {
		h.o.OnStatus(s.deviceID, false)
	}
}

func (h *Hub) get(deviceID int64) *session {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.sessions[deviceID]
}

// sendConfig sends the base interval and the device's enabled probes.
func (h *Hub) sendConfig(s *session) bool {
	probes, err := h.o.Store.ListProbes(s.ctx, s.deviceID)
	if err != nil {
		h.log.Error("ingest: cannot load probes", "device", s.deviceID, "err", err)
		return false
	}
	cfg := &ovpv1.Config{IntervalSec: uint32(h.o.ReportInterval / time.Second)}
	var ids []int64
	for _, p := range probes {
		if !p.Enabled {
			continue
		}
		ids = append(ids, p.ID)
		cfg.Probes = append(cfg.Probes, &ovpv1.ProbeSpec{
			Id: p.ID, Kind: p.Kind, Target: p.Target,
			IntervalSec: uint32(p.IntervalSec), TimeoutSec: uint32(p.TimeoutSec),
			Expect: p.Expect, ExpectStatus: uint32(p.ExpectStatus),
		})
	}
	s.setProbes(ids)
	return s.send(&ovpv1.HubMessage{Body: &ovpv1.HubMessage_Config{Config: cfg}})
}

// Online reports whether the device has a live connection.
func (h *Hub) Online(deviceID int64) bool { return h.get(deviceID) != nil }

// PushConfig re-sends Config; call it after the device's probes changed.
func (h *Hub) PushConfig(deviceID int64) {
	if s := h.get(deviceID); s != nil {
		h.sendConfig(s)
	}
}

// Boost asks the agent to report every second for the next 90 seconds.
func (h *Hub) Boost(deviceID int64) {
	if s := h.get(deviceID); s != nil {
		s.send(&ovpv1.HubMessage{Body: &ovpv1.HubMessage_SetRate{SetRate: &ovpv1.SetRate{IntervalSec: 1, TtlSec: 90}}})
	}
}

// RefreshHardware asks the agent to send its hardware inventory again.
func (h *Hub) RefreshHardware(deviceID int64) bool {
	s := h.get(deviceID)
	return s != nil && s.send(&ovpv1.HubMessage{Body: &ovpv1.HubMessage_RefreshHardware{RefreshHardware: &ovpv1.RefreshHardware{}}})
}

// SendUpgrade tells the agent to upgrade itself.
func (h *Hub) SendUpgrade(deviceID int64, u *ovpv1.Upgrade) bool {
	s := h.get(deviceID)
	return s != nil && s.send(&ovpv1.HubMessage{Body: &ovpv1.HubMessage_Upgrade{Upgrade: u}})
}

// Disconnect closes the device's connection with the given close code, for
// example ovpv1.CloseBadToken after its token was rotated or the device deleted.
func (h *Hub) Disconnect(deviceID int64, code int) {
	if s := h.get(deviceID); s != nil {
		s.close(code, "disconnected by hub")
	}
}

// OnUpgradeResult registers the callback for UpgradeResult frames.
func (h *Hub) OnUpgradeResult(fn func(deviceID int64, r *ovpv1.UpgradeResult)) {
	h.mu.Lock()
	h.onUpgrade = fn
	h.mu.Unlock()
}

// Close shuts the hub down: every session is closed with 1001 (going away)
// and new connections are refused. It may be called more than once.
func (h *Hub) Close() {
	h.mu.Lock()
	h.closed = true
	list := make([]*session, 0, len(h.sessions))
	for _, s := range h.sessions {
		list = append(list, s)
	}
	h.mu.Unlock()
	var wg sync.WaitGroup
	for _, s := range list {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.conn.Close(websocket.StatusGoingAway, "hub shutting down")
		}()
	}
	wg.Wait()
}
```

- [ ] **Step 6: 整理依赖并运行测试**

Run: `go mod tidy && go test ./hub/ingest/`
Expected: `ok  	github.com/tsix2019/omniviewplus/hub/ingest`

- [ ] **Step 7: 用竞态检测再跑一遍**

Run: `go test -race ./hub/ingest/`
Expected: `ok  	github.com/tsix2019/omniviewplus/hub/ingest`（需要本机有 C 编译器；没有时跳过这一步，CI 会跑）

- [ ] **Step 8: 提交**

```bash
git add hub/ingest go.mod go.sum
git commit -m "feat(hub): accept agent connections with device and enroll token auth"
```

---

### Task 13: 入站帧处理：Report、Hardware、NetInfo、UpgradeResult（`hub/ingest/frames.go`）

**Files:**
- Modify: `hub/ingest/frames.go`（整个文件替换）
- Test: `hub/ingest/frames_test.go`

**Interfaces:**
- Consumes：
  - 本包 Task 11：`type frameKind`、`kindReport`、`kindHardware`、`kindNetInfo`、`(*limiter).allow(k frameKind, now time.Time) (ok bool, kick bool)`、`type limits`（字段 `reportEvery`、`reportBurst`、`hardwareEvery`、`hardwareBurst`、`netInfoEvery`、`netInfoBurst`、`grace`、`quiet`）、`defaultLimits()`。
  - 本包 Task 12：`session` 的字段 `hub *Hub`、`deviceID int64`、`ctx context.Context`、`lim *limiter`，方法 `knownProbe(id int64) bool`；`Hub` 的字段 `o Options`（`o.Store`、`o.OnReport`、`o.OnProbe`）、`log *slog.Logger`、`lim limits`、`mu sync.Mutex`、`onUpgrade func(int64, *ovpv1.UpgradeResult)`；常量 `maxAgeMS = 3_600_000`；读循环对每一帧调用 `s.handle(now, &m)`，返回的 `code != 0` 时以该关闭码断开。测试辅助（`hub_test.go`）：`newEnv(t) *env`（字段 `st`、`clk`、`hub`、`reports`、`probes`）、`e.addDevice(t, name) (id int64, token string)`、`e.addProbe(t, dev, name, kind, enabled) int64`、`e.connect(t, hdr, hello) (*websocket.Conn, *ovpv1.Welcome, *ovpv1.Config)`、`e.waitFrames(t, n)`（等服务端处理完 n 帧）、`e.count(t, query, args...) int64`、`bearer(token)`、`helloMsg()`、`send(t, c, m)`、`wantClose(t, c, code)`、常量 `t0`、`ioTimeout`。
  - `hub/store`：`TouchDevice(id, tsMS int64)`、`AppendSamples([]store.SamplePoint)`（`SamplePoint{DeviceID int64; Metric, Label string; TS int64; Value float64}`）、`AppendProbeResults(deviceID int64, rs []*ovpv1.ProbeResult, recvMS int64, ageMS uint32)`、`store.NormalizeProbeTimes(rs, recvMS, ageMS)`、`SaveInventory(ctx, deviceID, kind string, json []byte) error`；测试里还用 `Flush(ctx)`、`LatestValue(deviceID, metric, label) (store.Latest, bool)`、`GetDevice`。
  - `proto/validate`：`validate.Report(*ovpv1.Report) error`（就地清洗并丢弃非法样本；超过帧上限时报错）、`validate.Hardware(*ovpv1.Hardware) error`、`validate.NetInfo(*ovpv1.NetInfo) error`、`validate.CleanString(s string, max int) string`、`validate.MaxHardwareBytes = 64 << 10`。
  - `ovpv1.CloseRateLimited = 4029`。
- Produces：

```go
// 替换 Task 12 的空实现。返回非 0 的 code 时读循环以该关闭码断开。
func (s *session) handle(now time.Time, m *ovpv1.AgentMessage) (code int, reason string)
```

各类帧的处理（规格 6.2、6.3、8.4）：

| 帧 | 处理 |
|---|---|
| `Report` | 过限流 → `TouchDevice(id, 收到时间)`（即使这份报告随后被丢弃，设备也确实在线）→ `validate.Report` 报错则丢弃 → `age_ms` 超过 1 小时丢弃 → 入库时间 = 收到时间 − `age_ms`，`AppendSamples` → 探测结果只保留最近一次下发的 `Config` 里的探测，时间规范化后 `AppendProbeResults`，逐条调用 `OnProbe` → 调用 `OnReport(id, 入库时间, 样本)` |
| `Hardware` / `NetInfo` | 过限流 → 校验 → `SaveInventory(…, "hardware" / "netinfo", json)` |
| `UpgradeResult` | 清洗 `version`（64 字符）和 `error`（256 字符）→ 调用 `OnUpgradeResult` 注册的回调；不限流 |
| 重复的 `Hello`、空帧 | 忽略 |

被限流丢弃的帧不做任何处理；限流器给出 `kick` 时返回 `(ovpv1.CloseRateLimited, "rate limit exceeded")`。`collected_at_ms` 是采集端时钟，服务端不使用。

- [ ] **Step 1: 写失败的测试**

`hub/ingest/frames_test.go`：

```go
package ingest

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/proto/validate"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

func sample(metric, label string, v float64) *ovpv1.Sample {
	return &ovpv1.Sample{Metric: metric, Label: label, Value: v}
}

func reportMsg(ageMS uint32, samples ...*ovpv1.Sample) *ovpv1.AgentMessage {
	return &ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_Report{Report: &ovpv1.Report{
		CollectedAtMs: 42, // the agent's clock is wrong on purpose; the hub must not use it
		AgeMs:         ageMS,
		Samples:       samples,
	}}}
}

func (e *env) flush(t *testing.T) {
	t.Helper()
	if err := e.st.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func (e *env) text(t *testing.T, q string, args ...any) string {
	t.Helper()
	var s string
	if err := e.st.Reader().QueryRow(q, args...).Scan(&s); err != nil {
		t.Fatalf("query %q: %v", q, err)
	}
	return s
}

func (e *env) waitReport(t *testing.T) reportEvent {
	t.Helper()
	select {
	case r := <-e.reports:
		return r
	case <-time.After(ioTimeout):
		t.Fatal("no OnReport callback")
		return reportEvent{}
	}
}

func (e *env) lastSeen(t *testing.T, id int64) int64 {
	t.Helper()
	d, err := e.st.GetDevice(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return d.LastSeen
}

func TestReportIsStoredAtReceiveTimeMinusAge(t *testing.T) {
	e := newEnv(t)
	id, tok := e.addDevice(t, "web-1")
	c, _, _ := e.connect(t, bearer(tok), helloMsg())

	e.clk.Advance(10 * time.Second)
	send(t, c, reportMsg(4000, sample("cpu.usage", "", 12.5), sample("disk.usage", "/", 40)))
	e.waitFrames(t, 1)
	want := t0 + 10_000 - 4_000

	ev := e.waitReport(t)
	if ev.id != id || ev.ts != want || len(ev.samples) != 2 || ev.samples[0].GetMetric() != "cpu.usage" {
		t.Fatalf("OnReport = %+v, want device %d at %d with 2 samples", ev, id, want)
	}
	e.flush(t)
	if got, ok := e.st.LatestValue(id, "cpu.usage", ""); !ok || got.TS != want || got.Value != 12.5 {
		t.Fatalf("latest cpu.usage = %+v, %v", got, ok)
	}
	if got, ok := e.st.LatestValue(id, "disk.usage", "/"); !ok || got.TS != want || got.Value != 40 {
		t.Fatalf("latest disk.usage = %+v, %v", got, ok)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM samples_raw WHERE ts = ?`, want); n != 2 {
		t.Fatalf("samples_raw rows at %d = %d, want 2", want, n)
	}
	if got := e.lastSeen(t, id); got != t0+10_000 {
		t.Fatalf("last_seen = %d, want the receive time %d", got, t0+10_000)
	}
}

func TestReportOlderThanOneHourIsDropped(t *testing.T) {
	e := newEnv(t)
	id, tok := e.addDevice(t, "web-1")
	c, _, _ := e.connect(t, bearer(tok), helloMsg())

	e.clk.Advance(10 * time.Second)
	send(t, c, reportMsg(3_600_001, sample("cpu.usage", "", 1)))
	e.waitFrames(t, 1)
	e.flush(t)
	if n := e.count(t, `SELECT COUNT(*) FROM samples_raw`); n != 0 {
		t.Fatalf("samples_raw = %d rows, a report older than one hour must be dropped", n)
	}
	select {
	case ev := <-e.reports:
		t.Fatalf("OnReport fired for a dropped report: %+v", ev)
	default:
	}
	if got := e.lastSeen(t, id); got != t0+10_000 {
		t.Fatalf("last_seen = %d; a dropped report still proves the device is alive", got)
	}

	// Exactly one hour old is still accepted.
	send(t, c, reportMsg(3_600_000, sample("cpu.usage", "", 2)))
	e.waitFrames(t, 1)
	if ev := e.waitReport(t); ev.ts != t0+10_000-3_600_000 {
		t.Fatalf("ts = %d, want %d", ev.ts, t0+10_000-3_600_000)
	}
}

func TestReportWithTooManySamplesIsDropped(t *testing.T) {
	e := newEnv(t)
	_, tok := e.addDevice(t, "web-1")
	c, _, _ := e.connect(t, bearer(tok), helloMsg())

	samples := make([]*ovpv1.Sample, validate.MaxSamples+1)
	for i := range samples {
		samples[i] = sample("cpu.usage", "", 1)
	}
	send(t, c, reportMsg(0, samples...))
	send(t, c, reportMsg(0, sample("cpu.usage", "", 2)))
	e.waitFrames(t, 2)
	if ev := e.waitReport(t); len(ev.samples) != 1 {
		t.Fatalf("OnReport got %d samples; the oversized report must be dropped and the next one handled", len(ev.samples))
	}
}

func TestProbeResultsAreFilteredAndNormalized(t *testing.T) {
	e := newEnv(t)
	id, tok := e.addDevice(t, "web-1")
	other, _ := e.addDevice(t, "web-2")
	p1 := e.addProbe(t, id, "p1", "http", true)
	p2 := e.addProbe(t, id, "p2", "tcp", false)
	p3 := e.addProbe(t, other, "p3", "tcp", true)
	c, _, _ := e.connect(t, bearer(tok), helloMsg())

	e.clk.Advance(10 * time.Second)
	m := reportMsg(2000)
	m.GetReport().ProbeResults = []*ovpv1.ProbeResult{
		{ProbeId: p1, CheckedAtMs: 5_000_000 - 30_000, Ok: false, LatencyMs: 5000, Detail: "timeout"},
		{ProbeId: p1, CheckedAtMs: 5_000_000, Ok: true, LatencyMs: 12},
		{ProbeId: p2, CheckedAtMs: 5_000_000, Ok: true}, // disabled: not in Config
		{ProbeId: p3, CheckedAtMs: 5_000_000, Ok: true}, // another device's probe
		{ProbeId: 999, CheckedAtMs: 5_000_000, Ok: true},
	}
	send(t, c, m)
	e.waitFrames(t, 1)

	newest := t0 + 10_000 - 2_000
	var got []probeEvent
	for len(e.probes) > 0 {
		got = append(got, <-e.probes)
	}
	if len(got) != 2 {
		t.Fatalf("OnProbe fired %d times, want 2 (only results of probes in the device's Config)", len(got))
	}
	if got[0].id != id || got[0].r.GetProbeId() != p1 || got[0].r.GetOk() || got[0].r.GetCheckedAtMs() != newest-30_000 || got[0].r.GetDetail() != "timeout" {
		t.Fatalf("first OnProbe = %+v", got[0].r)
	}
	if !got[1].r.GetOk() || got[1].r.GetCheckedAtMs() != newest || got[1].r.GetLatencyMs() != 12 {
		t.Fatalf("second OnProbe = %+v", got[1].r)
	}
	if ev := e.waitReport(t); ev.ts != newest || len(ev.samples) != 0 {
		t.Fatalf("OnReport = %+v", ev)
	}

	e.flush(t)
	if n := e.count(t, `SELECT COUNT(*) FROM probe_results_raw`); n != 2 {
		t.Fatalf("probe_results_raw = %d rows, want 2", n)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM probe_results_raw WHERE probe_id = ? AND ts IN (?, ?)`, p1, newest, newest-30_000); n != 2 {
		t.Fatalf("probe results are not stored at hub time")
	}
	if n := e.count(t, `SELECT last_checked_at FROM probes WHERE id = ?`, p1); n != newest {
		t.Fatalf("last_checked_at = %d, want %d", n, newest)
	}
	if n := e.count(t, `SELECT last_ok FROM probes WHERE id = ?`, p1); n != 1 {
		t.Fatalf("last_ok = %d, want 1 (the newest result succeeded)", n)
	}
}

func TestProbeAddedByPushConfigIsAccepted(t *testing.T) {
	e := newEnv(t)
	id, tok := e.addDevice(t, "web-1")
	c, _, _ := e.connect(t, bearer(tok), helloMsg())

	p := e.addProbe(t, id, "late", "tcp", true)
	m := reportMsg(0)
	m.GetReport().ProbeResults = []*ovpv1.ProbeResult{{ProbeId: p, CheckedAtMs: 1, Ok: true}}
	send(t, c, m)
	e.waitFrames(t, 1)
	if len(e.probes) != 0 {
		t.Fatal("a probe the agent was never told about must be ignored")
	}

	e.hub.PushConfig(id)
	if recv(t, c).GetConfig() == nil {
		t.Fatal("PushConfig did not send Config")
	}
	send(t, c, m)
	e.waitFrames(t, 1)
	if len(e.probes) != 1 {
		t.Fatalf("OnProbe fired %d times after PushConfig, want 1", len(e.probes))
	}
}

func TestHardwareAndNetInfoAreSaved(t *testing.T) {
	e := newEnv(t)
	id, tok := e.addDevice(t, "web-1")
	c, _, _ := e.connect(t, bearer(tok), helloMsg())

	send(t, c, &ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_Hardware{Hardware: &ovpv1.Hardware{
		Json: []byte(`{"cpu":{"model":"Intel N100","cores":4}}`)}}})
	send(t, c, &ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_NetInfo{NetInfo: &ovpv1.NetInfo{
		Json: []byte(`{"private_ips":["192.168.1.10"]}`)}}})
	e.waitFrames(t, 2)

	if s := e.text(t, `SELECT json FROM device_inventory WHERE device_id = ? AND kind = 'hardware'`, id); !strings.Contains(s, "Intel N100") {
		t.Fatalf("hardware inventory = %q", s)
	}
	if s := e.text(t, `SELECT json FROM device_inventory WHERE device_id = ? AND kind = 'netinfo'`, id); !strings.Contains(s, "192.168.1.10") {
		t.Fatalf("netinfo inventory = %q", s)
	}
	if n := e.count(t, `SELECT updated_at FROM device_inventory WHERE device_id = ? AND kind = 'hardware'`, id); n != t0 {
		t.Fatalf("updated_at = %d, want %d", n, t0)
	}
}

func TestOversizedHardwareIsRejected(t *testing.T) {
	e := newEnv(t)
	_, tok := e.addDevice(t, "web-1")
	c, _, _ := e.connect(t, bearer(tok), helloMsg())

	big := `{"x":"` + strings.Repeat("a", validate.MaxHardwareBytes) + `"}`
	send(t, c, &ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_Hardware{Hardware: &ovpv1.Hardware{Json: []byte(big)}}})
	e.waitFrames(t, 1)
	if n := e.count(t, `SELECT COUNT(*) FROM device_inventory`); n != 0 {
		t.Fatalf("device_inventory = %d rows; inventory above the size limit must be rejected", n)
	}
}

func TestHardwareRateLimitDropsExtraFrames(t *testing.T) {
	e := newEnv(t)
	id, tok := e.addDevice(t, "web-1")
	c, _, _ := e.connect(t, bearer(tok), helloMsg())

	for _, model := range []string{"first", "second", "third"} {
		send(t, c, &ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_Hardware{Hardware: &ovpv1.Hardware{
			Json: []byte(`{"cpu":{"model":"` + model + `"}}`)}}})
	}
	e.waitFrames(t, 3)
	if s := e.text(t, `SELECT json FROM device_inventory WHERE device_id = ? AND kind = 'hardware'`, id); !strings.Contains(s, "second") {
		t.Fatalf("hardware inventory = %q; the third frame within a minute must be dropped", s)
	}

	e.clk.Advance(30 * time.Second) // one token is back
	send(t, c, &ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_Hardware{Hardware: &ovpv1.Hardware{
		Json: []byte(`{"cpu":{"model":"fourth"}}`)}}})
	e.waitFrames(t, 1)
	if s := e.text(t, `SELECT json FROM device_inventory WHERE device_id = ? AND kind = 'hardware'`, id); !strings.Contains(s, "fourth") {
		t.Fatalf("hardware inventory = %q after the bucket refilled", s)
	}
}

func TestUpgradeResultCallback(t *testing.T) {
	e := newEnv(t)
	id, tok := e.addDevice(t, "web-1")
	type result struct {
		id int64
		r  *ovpv1.UpgradeResult
	}
	got := make(chan result, 1)
	e.hub.OnUpgradeResult(func(deviceID int64, r *ovpv1.UpgradeResult) { got <- result{deviceID, r} })
	c, _, _ := e.connect(t, bearer(tok), helloMsg())

	send(t, c, &ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_UpgradeResult{UpgradeResult: &ovpv1.UpgradeResult{
		Version: "0.2.0", Ok: false, Error: "checksum\x00 mismatch " + strings.Repeat("x", 400)}}})
	e.waitFrames(t, 1)
	select {
	case res := <-got:
		if res.id != id || res.r.GetVersion() != "0.2.0" || res.r.GetOk() {
			t.Fatalf("callback got %+v", res)
		}
		if msg := res.r.GetError(); strings.ContainsRune(msg, 0) || len([]rune(msg)) > 256 || !strings.HasPrefix(msg, "checksum") {
			t.Fatalf("error text was not cleaned: %d runes", len([]rune(msg)))
		}
	default:
		t.Fatal("OnUpgradeResult callback was not called")
	}
}

func TestRepeatedHelloIsIgnored(t *testing.T) {
	e := newEnv(t)
	_, tok := e.addDevice(t, "web-1")
	c, _, _ := e.connect(t, bearer(tok), helloMsg())

	send(t, c, helloMsg())
	send(t, c, &ovpv1.AgentMessage{})
	send(t, c, reportMsg(0, sample("cpu.usage", "", 1)))
	e.waitFrames(t, 3)
	if ev := e.waitReport(t); len(ev.samples) != 1 {
		t.Fatalf("OnReport = %+v", ev)
	}
}

func TestSustainedReportFloodIsDisconnectedWith4029(t *testing.T) {
	e := newEnv(t)
	_, tok := e.addDevice(t, "web-1")
	l := defaultLimits()
	l.reportBurst = 2 // steady state: 2 frames per second, nothing saved up
	e.hub.lim = l
	c, _, _ := e.connect(t, bearer(tok), helloMsg())

	// Three reports per second: two pass, the third is dropped. The first
	// drop happens at second 0, so the 30 second grace ends with the drop
	// at second 30.
	for sec := 0; sec <= 30; sec++ {
		for i := 0; i < 3; i++ {
			send(t, c, reportMsg(0, sample("cpu.usage", "", float64(i))))
		}
		e.waitFrames(t, 3)
		e.clk.Advance(time.Second)
	}
	wantClose(t, c, ovpv1.CloseRateLimited)
	if n := len(e.reports); n != 62 {
		t.Fatalf("OnReport fired %d times, want 62 (2 per second for 31 seconds)", n)
	}
}

func TestShortBurstIsNotDisconnected(t *testing.T) {
	e := newEnv(t)
	_, tok := e.addDevice(t, "web-1")
	l := defaultLimits()
	l.reportBurst = 2
	e.hub.lim = l
	c, _, _ := e.connect(t, bearer(tok), helloMsg())

	// 20 seconds over the limit, then well-behaved again.
	for sec := 0; sec < 20; sec++ {
		for i := 0; i < 3; i++ {
			send(t, c, reportMsg(0, sample("cpu.usage", "", 1)))
		}
		e.waitFrames(t, 3)
		e.clk.Advance(time.Second)
	}
	for len(e.reports) > 0 {
		<-e.reports
	}
	e.clk.Advance(30 * time.Second)
	send(t, c, reportMsg(0, sample("cpu.usage", "", 7)))
	e.waitFrames(t, 1)
	if ev := e.waitReport(t); ev.samples[0].GetValue() != 7 {
		t.Fatalf("OnReport = %+v; the connection must survive a short burst", ev)
	}
}
```

- [ ] **Step 2: 运行测试，确认失败**

Run: `go test ./hub/ingest/`
Expected: FAIL。例如 `TestReportIsStoredAtReceiveTimeMinusAge` 报 `no OnReport callback`、`TestSustainedReportFloodIsDisconnectedWith4029` 报关闭码不符（空的 `handle` 什么都不做）。Task 12 的测试仍然通过。

- [ ] **Step 3: 实现——用下面的内容整个替换 `hub/ingest/frames.go`**

```go
package ingest

import (
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

// handle processes one frame from the agent. A non-zero code asks the read
// loop to close the connection with that code and reason.
func (s *session) handle(now time.Time, m *ovpv1.AgentMessage) (code int, reason string) {
	var kind frameKind
	switch m.GetBody().(type) {
	case *ovpv1.AgentMessage_Report:
		kind = kindReport
	case *ovpv1.AgentMessage_Hardware:
		kind = kindHardware
	case *ovpv1.AgentMessage_NetInfo:
		kind = kindNetInfo
	case *ovpv1.AgentMessage_UpgradeResult:
		s.handleUpgradeResult(m.GetUpgradeResult())
		return 0, ""
	default:
		return 0, "" // a repeated Hello or an empty frame
	}

	ok, kick := s.lim.allow(kind, now)
	if kick {
		s.hub.log.Warn("ingest: rate limit exceeded, disconnecting", "device", s.deviceID)
		return ovpv1.CloseRateLimited, "rate limit exceeded"
	}
	if !ok {
		return 0, ""
	}

	switch kind {
	case kindReport:
		s.handleReport(now, m.GetReport())
	case kindHardware:
		if h := m.GetHardware(); h != nil {
			if err := validate.Hardware(h); err != nil {
				s.hub.log.Debug("ingest: invalid hardware inventory", "device", s.deviceID, "err", err)
				break
			}
			s.saveInventory("hardware", h.GetJson())
		}
	case kindNetInfo:
		if n := m.GetNetInfo(); n != nil {
			if err := validate.NetInfo(n); err != nil {
				s.hub.log.Debug("ingest: invalid netinfo", "device", s.deviceID, "err", err)
				break
			}
			s.saveInventory("netinfo", n.GetJson())
		}
	}
	return 0, ""
}

func (s *session) saveInventory(kind string, doc []byte) {
	if err := s.hub.o.Store.SaveInventory(s.ctx, s.deviceID, kind, doc); err != nil {
		s.hub.log.Error("ingest: cannot save inventory", "device", s.deviceID, "kind", kind, "err", err)
	}
}

func (s *session) handleReport(now time.Time, r *ovpv1.Report) {
	if r == nil {
		return
	}
	h := s.hub
	recvMS := now.UnixMilli()
	// The device is alive even if this report turns out to be unusable.
	h.o.Store.TouchDevice(s.deviceID, recvMS)

	if err := validate.Report(r); err != nil {
		h.log.Debug("ingest: invalid report", "device", s.deviceID, "err", err)
		return
	}
	age := r.GetAgeMs()
	if age > maxAgeMS {
		return
	}
	ts := recvMS - int64(age)

	samples := r.GetSamples()
	if len(samples) > 0 {
		points := make([]store.SamplePoint, len(samples))
		for i, sm := range samples {
			points[i] = store.SamplePoint{
				DeviceID: s.deviceID, Metric: sm.GetMetric(), Label: sm.GetLabel(), TS: ts, Value: sm.GetValue(),
			}
		}
		h.o.Store.AppendSamples(points)
	}

	var results []*ovpv1.ProbeResult
	for _, pr := range r.GetProbeResults() {
		if s.knownProbe(pr.GetProbeId()) {
			results = append(results, pr)
		}
	}
	if len(results) > 0 {
		// Rewrite the agent's timestamps to hub time first, so the stored
		// rows and the callbacks agree. Normalizing is idempotent, so the
		// store computes the same values again.
		store.NormalizeProbeTimes(results, recvMS, age)
		h.o.Store.AppendProbeResults(s.deviceID, results, recvMS, age)
		if h.o.OnProbe != nil {
			for _, pr := range results {
				h.o.OnProbe(s.deviceID, pr)
			}
		}
	}

	if h.o.OnReport != nil {
		h.o.OnReport(s.deviceID, ts, samples)
	}
}

func (s *session) handleUpgradeResult(r *ovpv1.UpgradeResult) {
	if r == nil {
		return
	}
	r.Version = validate.CleanString(r.GetVersion(), 64)
	r.Error = validate.CleanString(r.GetError(), 256)
	s.hub.mu.Lock()
	fn := s.hub.onUpgrade
	s.hub.mu.Unlock()
	if fn != nil {
		fn(s.deviceID, r)
	}
}
```

- [ ] **Step 4: 运行测试，确认通过**

Run: `go test ./hub/ingest/`
Expected: `ok  	github.com/tsix2019/omniviewplus/hub/ingest`

- [ ] **Step 5: 确认整个仓库仍可编译、静态检查通过**

Run: `go build ./... && go vet ./hub/...`
Expected: 没有输出，退出码 0。

- [ ] **Step 6: 提交**

```bash
git add hub/ingest
git commit -m "feat(hub): ingest reports, inventory and upgrade results"
```

---

### Task 14: `ovp-hub` 命令：serve、version、backup、doctor（`hub/cmd/ovp-hub`）

**Files:**
- Create: `hub/cmd/ovp-hub/main.go`
- Create: `hub/cmd/ovp-hub/serve.go`
- Create: `hub/cmd/ovp-hub/admin.go`
- Test: `hub/cmd/ovp-hub/main_test.go`

**Interfaces:**
- Consumes：
  - `hub/config`：`config.Load(args []string, getenv func(string) string) (*config.Config, []string, error)`（`-h`/`--help` 时返回 `flag.ErrHelp`；第二个返回值是剩余的位置参数）、`config.FlagUsage() string`、`config.ClientIP(r *http.Request, trusted []netip.Prefix) string`；`Config` 的字段 `Listen`、`DataDir`、`TLSCert`、`TLSKey`、`TrustedProxies []netip.Prefix`、`ReportInterval`、`Retention{Raw, M1, H1, Alerts, Audit}`、`MinFreeMB int`、`Backup{Dir, Interval, Keep}`、`MasterKey`，方法 `DBPath() string`、`SlogLevel() slog.Level`。命令行参数有 `--data-dir`、`--listen`、`--backup-interval`、`--min-free-mb` 等。
  - `hub/secret`：`secret.Open(dataDir, envKey string) (*secret.Box, error)`（`envKey` 为空且 `<dataDir>/master.key` 不存在时会生成该文件）。
  - `hub/store`：`store.Open(ctx, path string, clk clock.Clock) (*store.Store, error)`、`Close() error`、`SchemaVersion(ctx) (int, error)`、`IntegrityCheck(ctx) ([]string, error)`（数据库完好时返回空切片）。
  - `hub/maintenance`：`maintenance.New(maintenance.Options{Store, Clock, Logger, DataDir, MinFreeMB, RetentionRaw, RetentionM1, RetentionH1, RetentionAlerts, RetentionAudit, BackupDir, BackupInterval, BackupKeep}) *maintenance.Runner`、`(*Runner).Run(ctx)`（阻塞到 ctx 结束）、`maintenance.BackupTo(ctx, st, file string) error`（文件已存在时报错）、`maintenance.ListBackups(dir) ([]maintenance.BackupInfo, error)`（`BackupInfo{Name string; Size int64; CreatedAt int64}`，最新的在前）、`maintenance.DiskFree(dir) (uint64, error)`。
  - `hub/ingest`：`ingest.New(ingest.Options{Store, Clock, ReportInterval, HubVersion, OnReport, OnProbe, OnStatus}) *ingest.Hub`（实现 `http.Handler`）、`(*Hub).Close()`。
  - `proto/meta`：`meta.Version`、`meta.VersionText(binary string) string`（规格第 4 节的三行输出）。
  - `internal/clock`：`clock.Real()`。
- Produces：可执行文件 `ovp-hub`，以及供计划 4、5、7 接入的扩展点（下表）。本任务没有其他包要导入的 Go 接口。

`ovp-hub serve` 的装配顺序照规格 19.1：`config` → `secret.Open` → `store.Open` →（`stream.NewBus`）→ `ingest.New` →（`api.New`）→（`notify.NewDispatcher` → `alert.NewEngine`）→（`update`）→ `maintenance` → 启动 HTTP 服务。括号里的步骤属于后续计划，本任务在对应位置留下带标记的注释：

| 标记（源码里的注释） | 文件 | 谁来用 | 做什么 |
|---|---|---|---|
| `// cmd:extend` | `main.go` 的 `commands()` | 计划 4、7 | 在切片里追加 `user`、`update` 子命令 |
| `// app:fields` | `serve.go` 的 `app` 结构 | 计划 4、5、7 | 追加 `bus`、`api`、`alerts` 等字段 |
| `// wire:bus` | `serve.go` 的 `(*app).serve` | 计划 4 | `stream.NewBus()`，并把发布函数追加到 `a.reportSinks`、`a.probeSinks`、`a.statusSinks` |
| `// wire:api` | 同上 | 计划 4 | `api.New(api.Deps{…})`，`a.mux.Handle("/api/v1/", …)`，静态页面挂 `a.mux.Handle("/", …)` |
| `// wire:alert` | 同上 | 计划 5 | `notify.NewDispatcher`、`alert.NewEngine`、`RegisterRoutes`、`a.background(engine.Run)` |
| `// wire:update` | 同上 | 计划 7 | 更新检查、`/dl/`、`/install.sh`、`/install.ps1` 路由，`a.ing.OnUpgradeResult(…)` |

扩展时可用的成员：`a.cfg`、`a.clk`、`a.log`、`a.box`、`a.st`、`a.ing`、`a.mux`（`*http.ServeMux`，Go 1.22 起支持 `"GET /path"` 形式的模式）、`a.background(fn func(ctx context.Context))`（登记一个随服务启动、关停时取消并等待结束的后台协程）、三个 `…Sinks` 切片（`ingest` 的回调会依次调用里面的每个函数；只能在 `listenAndServe` 之前追加）。

真实客户端 IP：根处理器外面包了一层 `realIP`，在直连对端属于 `trusted_proxies` 时把 `r.RemoteAddr` 改写成 `X-Forwarded-For` 推出的地址。所以 `ingest`（记录 `last_ip`）和以后的 API 处理器直接读 `r.RemoteAddr` 即可。

- [ ] **Step 1: 写失败的测试**

`hub/cmd/ovp-hub/main_test.go`：

```go
package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/tsix2019/omniviewplus/hub/secret"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/meta"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

const waitTimeout = 30 * time.Second // upper bound for waits, not a sleep

// syncBuffer is a bytes.Buffer that may be written from another goroutine.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// isolateEnv makes the commands ignore the OVP_* variables of the machine
// running the tests.
func isolateEnv(t *testing.T) {
	t.Helper()
	old := getenv
	getenv = func(string) string { return "" }
	t.Cleanup(func() { getenv = old })
}

func runCmd(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	isolateEnv(t)
	var out, errOut bytes.Buffer
	code = run(context.Background(), args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func createDatabase(t *testing.T, dir string) {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(dir, "ovp.db"), clock.Real())
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestVersion(t *testing.T) {
	code, out, _ := runCmd(t, "version")
	if code != 0 {
		t.Fatalf("exit code %d", code)
	}
	if strings.TrimSpace(out) != strings.TrimSpace(meta.VersionText("ovp-hub")) {
		t.Fatalf("version output:\n%s", out)
	}
	for _, want := range []string{"ovp-hub " + meta.Version, meta.RepoURL, "Contact: " + meta.ContactEmail} {
		if !strings.Contains(out, want) {
			t.Fatalf("version output lacks %q:\n%s", want, out)
		}
	}
}

func TestUnknownCommandAndHelp(t *testing.T) {
	code, _, errOut := runCmd(t, "frobnicate")
	if code != 2 || !strings.Contains(errOut, `unknown command "frobnicate"`) {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	for _, args := range [][]string{{"help"}, {"--help"}, {"serve", "-h"}} {
		code, out, _ := runCmd(t, args...)
		if code != 0 {
			t.Fatalf("%v: exit code %d", args, code)
		}
		for _, want := range []string{"serve", "version", "backup", "doctor", "--data-dir", "OVP_LISTEN"} {
			if !strings.Contains(out, want) {
				t.Fatalf("%v: usage lacks %q:\n%s", args, want, out)
			}
		}
	}
	if code, _, errOut := runCmd(t, "serve", "--data-dir", t.TempDir(), "--report-interval", "1s"); code != 2 || !strings.Contains(errOut, "report_interval") {
		t.Fatalf("invalid config: code %d, stderr %q", code, errOut)
	}
}

func TestServe(t *testing.T) {
	isolateEnv(t)
	dir := filepath.Join(t.TempDir(), "data") // serve creates it
	addrc := make(chan net.Addr, 1)
	testOnListen = func(a net.Addr) { addrc <- a }
	t.Cleanup(func() { testOnListen = nil })

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var logs syncBuffer
	done := make(chan int, 1)
	go func() {
		// No explicit "serve": it is the default command.
		done <- run(ctx, []string{"--data-dir", dir, "--listen", "127.0.0.1:0", "--backup-interval", "0"}, io.Discard, &logs)
	}()

	var addr string
	select {
	case a := <-addrc:
		addr = a.String()
	case code := <-done:
		t.Fatalf("serve exited early with code %d:\n%s", code, logs.String())
	case <-time.After(waitTimeout):
		t.Fatal("serve did not start listening")
	}

	resp, err := http.Get("http://" + addr + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || strings.TrimSpace(string(body)) != `{"status":"ok"}` {
		t.Fatalf("/healthz = %d %q", resp.StatusCode, body)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/json" {
		t.Fatalf("/healthz content type %q", ct)
	}

	resp, err = http.Get("http://" + addr + "/api/v1/devices")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 404 {
		t.Fatalf("an unregistered route returned %d, want 404", resp.StatusCode)
	}

	// /ws/agent is wired to ingest: an unknown device token is closed with 4003.
	hdr := http.Header{}
	hdr.Set("Authorization", "Bearer ovp_dev_"+strings.Repeat("A", 43))
	dctx, dcancel := context.WithTimeout(context.Background(), waitTimeout)
	defer dcancel()
	c, _, err := websocket.Dial(dctx, "ws://"+addr+"/ws/agent", &websocket.DialOptions{
		HTTPHeader: hdr, Subprotocols: []string{ovpv1.Subprotocol}})
	if err != nil {
		t.Fatalf("dial /ws/agent: %v", err)
	}
	defer c.CloseNow()
	if _, _, err := c.Read(dctx); websocket.CloseStatus(err) != ovpv1.CloseBadToken {
		t.Fatalf("/ws/agent answered %v, want close code 4003", err)
	}

	for _, name := range []string{"ovp.db", "master.key"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("serve did not create %s: %v", name, err)
		}
	}

	cancel()
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("serve exited with code %d:\n%s", code, logs.String())
		}
	case <-time.After(waitTimeout):
		t.Fatal("serve did not stop after its context was cancelled")
	}
	if _, err := http.Get("http://" + addr + "/healthz"); err == nil {
		t.Fatal("the listener is still open after shutdown")
	}
}

func TestServeFailsWhenPortIsTaken(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	code, _, errOut := runCmd(t, "serve", "--data-dir", t.TempDir(), "--listen", ln.Addr().String(), "--backup-interval", "0")
	if code != 1 {
		t.Fatalf("exit code %d, want 1; stderr:\n%s", code, errOut)
	}
}

func TestBackupCommand(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(t.TempDir(), "snapshot.db")

	if code, _, errOut := runCmd(t, "backup", "--data-dir", dir, out); code != 1 || !strings.Contains(errOut, "no database") {
		t.Fatalf("backup without a database: code %d, stderr %q", code, errOut)
	}
	createDatabase(t, dir)
	if code, _, _ := runCmd(t, "backup", "--data-dir", dir); code != 2 {
		t.Fatalf("backup without a file argument: code %d, want 2", code)
	}

	code, stdout, errOut := runCmd(t, "backup", "--data-dir", dir, out)
	if code != 0 {
		t.Fatalf("backup: code %d, stderr %q", code, errOut)
	}
	if !strings.Contains(stdout, out) || !strings.Contains(stdout, "master.key") {
		t.Fatalf("backup output:\n%s", stdout)
	}
	// The snapshot is a complete database of its own.
	st, err := store.Open(context.Background(), out, clock.Real())
	if err != nil {
		t.Fatalf("the backup cannot be opened: %v", err)
	}
	st.Close()

	if code, _, _ := runCmd(t, "backup", "--data-dir", dir, out); code != 1 {
		t.Fatalf("backup onto an existing file: code %d, want 1 (never overwrite)", code)
	}
}

func TestDoctor(t *testing.T) {
	// A data directory that does not exist is a failure.
	missing := filepath.Join(t.TempDir(), "nope")
	code, out, _ := runCmd(t, "doctor", "--data-dir", missing)
	if code != 1 || !strings.Contains(out, "[fail] data directory") {
		t.Fatalf("missing data dir: code %d\n%s", code, out)
	}

	// An empty data directory is fine: nothing has been started yet.
	dir := t.TempDir()
	code, out, _ = runCmd(t, "doctor", "--data-dir", dir, "--min-free-mb", "0")
	if code != 0 || !strings.Contains(out, "[ok]   data directory") || !strings.Contains(out, "[warn] database") {
		t.Fatalf("empty data dir: code %d\n%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "master.key")); !os.IsNotExist(err) {
		t.Fatal("doctor must not create master.key")
	}

	createDatabase(t, dir)
	if _, err := secret.Open(dir, ""); err != nil {
		t.Fatal(err)
	}
	code, out, _ = runCmd(t, "doctor", "--data-dir", dir, "--min-free-mb", "0")
	if code != 0 {
		t.Fatalf("healthy data dir: code %d\n%s", code, out)
	}
	for _, want := range []string{"[ok]   master key", "[ok]   database", "integrity ok", "[ok]   disk space", "[warn] backups"} {
		if !strings.Contains(out, want) {
			t.Fatalf("doctor output lacks %q:\n%s", want, out)
		}
	}

	// A damaged key file and an impossible free-space requirement both fail.
	if err := os.WriteFile(filepath.Join(dir, "master.key"), []byte("not a key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, _ = runCmd(t, "doctor", "--data-dir", dir, "--min-free-mb", "2000000000")
	if code != 1 || !strings.Contains(out, "[fail] master key") || !strings.Contains(out, "[fail] disk space") {
		t.Fatalf("damaged data dir: code %d\n%s", code, out)
	}
}
```

- [ ] **Step 2: 运行测试，确认失败**

Run: `go test ./hub/cmd/ovp-hub/`
Expected: 编译失败，输出包含 `undefined: run`。

- [ ] **Step 3: 实现 `hub/cmd/ovp-hub/main.go`**

```go
// Command ovp-hub is the OmniViewPlus server.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/tsix2019/omniviewplus/hub/config"
	"github.com/tsix2019/omniviewplus/proto/meta"
)

// command is one subcommand. run returns the process exit code.
type command struct {
	name    string
	summary string
	run     func(ctx context.Context, args []string, stdout, stderr io.Writer) int
}

func commands() []command {
	return []command{
		{"serve", "start the hub (default command)", cmdServe},
		{"version", "print version and contact information", cmdVersion},
		{"backup", "back up the database now: ovp-hub backup [flags] <file>", cmdBackup},
		{"doctor", "check data directory, database integrity and disk space", cmdDoctor},
		// cmd:extend - later plans append their subcommands here
		// (plan 4: "user", plan 7: "update").
	}
}

// getenv is replaced in tests.
var getenv = os.Getenv

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

// run dispatches to a subcommand. Without one, or when the first argument is
// a flag, it runs serve.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	name := "serve"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		name, args = args[0], args[1:]
	}
	if name == "help" {
		usage(stdout)
		return 0
	}
	for _, c := range commands() {
		if c.name == name {
			return c.run(ctx, args, stdout, stderr)
		}
	}
	fmt.Fprintf(stderr, "ovp-hub: unknown command %q\n\n", name)
	usage(stderr)
	return 2
}

func usage(w io.Writer) {
	fmt.Fprintln(w, "Usage: ovp-hub [command] [flags]")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Commands:")
	for _, c := range commands() {
		fmt.Fprintf(w, "  %-9s %s\n", c.name, c.summary)
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Flags (each can also be set by the environment variable in brackets")
	fmt.Fprintln(w, "or in <data_dir>/config.yaml; flags win over environment over file):")
	fmt.Fprint(w, config.FlagUsage())
}

// loadConfig reads flags, environment and config file. When ok is false the
// command must exit with code (help was printed or the configuration is
// invalid).
func loadConfig(args []string, stdout, stderr io.Writer) (cfg *config.Config, rest []string, code int, ok bool) {
	cfg, rest, err := config.Load(args, getenv)
	if errors.Is(err, flag.ErrHelp) {
		usage(stdout)
		return nil, nil, 0, false
	}
	if err != nil {
		fmt.Fprintf(stderr, "ovp-hub: %v\n", err)
		return nil, nil, 2, false
	}
	return cfg, rest, 0, true
}

func cmdVersion(_ context.Context, _ []string, stdout, _ io.Writer) int {
	fmt.Fprintln(stdout, strings.TrimRight(meta.VersionText("ovp-hub"), "\n"))
	return 0
}
```

- [ ] **Step 4: 实现 `hub/cmd/ovp-hub/serve.go`**

```go
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/hub/config"
	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/maintenance"
	"github.com/tsix2019/omniviewplus/hub/secret"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/meta"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

// shutdownGrace bounds how long in-flight HTTP requests may take to finish
// when the hub stops. It is an I/O deadline and uses real time.
const shutdownGrace = 5 * time.Second

// testOnListen, when set by a test, receives the listening address.
var testOnListen func(net.Addr)

// app is everything `ovp-hub serve` wires together. Later plans extend it at
// the comments marked "app:fields" and "wire:...".
type app struct {
	cfg *config.Config
	clk clock.Clock
	log *slog.Logger
	box *secret.Box
	st  *store.Store
	ing *ingest.Hub
	mux *http.ServeMux
	// app:fields - later plans add their components here
	// (plan 4: bus *stream.Bus, api *api.Server; plan 5: alerts *alert.Engine).

	// Receivers of the ingest callbacks. Append to these only before
	// listenAndServe starts; they are read without locking afterwards.
	reportSinks []func(deviceID int64, tsMS int64, samples []*ovpv1.Sample)
	probeSinks  []func(deviceID int64, r *ovpv1.ProbeResult)
	statusSinks []func(deviceID int64, online bool)

	tasks []func(ctx context.Context)
}

// background registers a goroutine that runs while the hub serves. Its
// context is cancelled on shutdown and serve waits for it to return.
func (a *app) background(fn func(ctx context.Context)) { a.tasks = append(a.tasks, fn) }

func (a *app) onReport(deviceID int64, tsMS int64, samples []*ovpv1.Sample) {
	for _, fn := range a.reportSinks {
		fn(deviceID, tsMS, samples)
	}
}

func (a *app) onProbe(deviceID int64, r *ovpv1.ProbeResult) {
	for _, fn := range a.probeSinks {
		fn(deviceID, r)
	}
}

func (a *app) onStatus(deviceID int64, online bool) {
	for _, fn := range a.statusSinks {
		fn(deviceID, online)
	}
}

func cmdServe(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	cfg, rest, code, ok := loadConfig(args, stdout, stderr)
	if !ok {
		return code
	}
	if len(rest) > 0 {
		fmt.Fprintf(stderr, "ovp-hub serve: unexpected argument %q\n", rest[0])
		return 2
	}
	log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: cfg.SlogLevel()}))
	slog.SetDefault(log)
	a := &app{cfg: cfg, clk: clock.Real(), log: log, mux: http.NewServeMux()}
	if err := a.serve(ctx); err != nil {
		log.Error("ovp-hub: stopped with an error", "err", err)
		return 1
	}
	return 0
}

// serve builds the components in dependency order and blocks until ctx ends
// or the HTTP server fails.
func (a *app) serve(ctx context.Context) error {
	cfg := a.cfg
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return fmt.Errorf("data directory: %w", err)
	}
	box, err := secret.Open(cfg.DataDir, cfg.MasterKey)
	if err != nil {
		return err
	}
	a.box = box

	st, err := store.Open(ctx, cfg.DBPath(), a.clk)
	if err != nil {
		return err
	}
	a.st = st
	defer st.Close() // commits buffered samples

	// wire:bus - plan 4 creates the event bus here (stream.NewBus) and
	// appends its publishers to a.reportSinks, a.probeSinks, a.statusSinks.

	a.ing = ingest.New(ingest.Options{
		Store:          st,
		Clock:          a.clk,
		ReportInterval: cfg.ReportInterval,
		HubVersion:     meta.Version,
		OnReport:       a.onReport,
		OnProbe:        a.onProbe,
		OnStatus:       a.onStatus,
	})
	a.mux.HandleFunc("GET /healthz", healthz)
	a.mux.Handle("GET /ws/agent", a.ing)

	// wire:api - plan 4 creates the REST server here (api.New) and mounts
	// it: a.mux.Handle("/api/v1/", ...); the web panel goes on "/".

	// wire:alert - plan 5 creates notify.NewDispatcher and alert.NewEngine
	// here, calls RegisterRoutes and a.background(engine.Run).

	// wire:update - plan 7 adds the update checker, the /dl/ and installer
	// routes and a.ing.OnUpgradeResult here.

	m := maintenance.New(maintenance.Options{
		Store:           st,
		Clock:           a.clk,
		Logger:          a.log,
		DataDir:         cfg.DataDir,
		MinFreeMB:       cfg.MinFreeMB,
		RetentionRaw:    cfg.Retention.Raw,
		RetentionM1:     cfg.Retention.M1,
		RetentionH1:     cfg.Retention.H1,
		RetentionAlerts: cfg.Retention.Alerts,
		RetentionAudit:  cfg.Retention.Audit,
		BackupDir:       cfg.Backup.Dir,
		BackupInterval:  cfg.Backup.Interval,
		BackupKeep:      cfg.Backup.Keep,
	})
	a.background(m.Run)

	return a.listenAndServe(ctx)
}

func healthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, `{"status":"ok"}`+"\n")
}

// realIP rewrites r.RemoteAddr to the real client address when the request
// came through a trusted proxy, so that handlers can simply read RemoteAddr.
func realIP(next http.Handler, trusted []netip.Prefix) http.Handler {
	if len(trusted) == 0 {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, port, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			port = "0"
		}
		r.RemoteAddr = net.JoinHostPort(config.ClientIP(r, trusted), port)
		next.ServeHTTP(w, r)
	})
}

// listenAndServe starts the background tasks and the HTTP server, then waits
// for ctx to end and shuts everything down in order: agents are told to go
// away, in-flight requests finish, background tasks stop.
func (a *app) listenAndServe(ctx context.Context) error {
	ln, err := net.Listen("tcp", a.cfg.Listen)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler:           realIP(a.mux, a.cfg.TrustedProxies),
		ReadHeaderTimeout: 10 * time.Second,
		ErrorLog:          slog.NewLogLogger(a.log.Handler(), slog.LevelWarn),
	}

	taskCtx, stopTasks := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	for _, fn := range a.tasks {
		wg.Add(1)
		go func() {
			defer wg.Done()
			fn(taskCtx)
		}()
	}

	errc := make(chan error, 1)
	go func() {
		if a.cfg.TLSCert != "" {
			errc <- srv.ServeTLS(ln, a.cfg.TLSCert, a.cfg.TLSKey)
		} else {
			errc <- srv.Serve(ln)
		}
	}()
	a.log.Info("ovp-hub: listening", "addr", ln.Addr().String(), "version", meta.Version,
		"tls", a.cfg.TLSCert != "", "data_dir", a.cfg.DataDir)
	if testOnListen != nil {
		testOnListen(ln.Addr())
	}

	select {
	case err = <-errc:
	case <-ctx.Done():
		a.log.Info("ovp-hub: shutting down")
		err = nil
	}
	a.ing.Close()
	sctx, cancel := context.WithTimeout(context.Background(), shutdownGrace)
	if serr := srv.Shutdown(sctx); serr != nil {
		srv.Close()
	}
	cancel()
	stopTasks()
	wg.Wait()
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}
	return err
}
```

- [ ] **Step 5: 实现 `hub/cmd/ovp-hub/admin.go`**

```go
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/tsix2019/omniviewplus/hub/config"
	"github.com/tsix2019/omniviewplus/hub/maintenance"
	"github.com/tsix2019/omniviewplus/hub/secret"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

// cmdBackup implements `ovp-hub backup [flags] <file>`. It may run while the
// hub is serving: the snapshot is taken with VACUUM INTO.
func cmdBackup(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	cfg, rest, code, ok := loadConfig(args, stdout, stderr)
	if !ok {
		return code
	}
	if len(rest) != 1 {
		fmt.Fprintln(stderr, "usage: ovp-hub backup [flags] <file>")
		return 2
	}
	file := rest[0]
	if _, err := os.Stat(cfg.DBPath()); err != nil {
		fmt.Fprintf(stderr, "ovp-hub backup: no database at %s\n", cfg.DBPath())
		return 1
	}
	st, err := store.Open(ctx, cfg.DBPath(), clock.Real())
	if err != nil {
		fmt.Fprintf(stderr, "ovp-hub backup: %v\n", err)
		return 1
	}
	defer st.Close()
	if err := maintenance.BackupTo(ctx, st, file); err != nil {
		fmt.Fprintf(stderr, "ovp-hub backup: %v\n", err)
		return 1
	}
	var size int64
	if fi, err := os.Stat(file); err == nil {
		size = fi.Size()
	}
	fmt.Fprintf(stdout, "backup written to %s (%d bytes)\n", file, size)
	fmt.Fprintln(stdout, "note: master.key is not part of the backup. Keep it with the backup; without it")
	fmt.Fprintln(stdout, "notification channel secrets and two-factor settings must be configured again.")
	return 0
}

// report prints doctor findings and remembers whether any check failed.
type report struct {
	w      io.Writer
	failed bool
}

func (r *report) ok(check, format string, args ...any) {
	fmt.Fprintf(r.w, "[ok]   %s: %s\n", check, fmt.Sprintf(format, args...))
}

func (r *report) warn(check, format string, args ...any) {
	fmt.Fprintf(r.w, "[warn] %s: %s\n", check, fmt.Sprintf(format, args...))
}

func (r *report) fail(check, format string, args ...any) {
	r.failed = true
	fmt.Fprintf(r.w, "[fail] %s: %s\n", check, fmt.Sprintf(format, args...))
}

// cmdDoctor implements `ovp-hub doctor`: it checks the data directory, the
// master key, the database, free disk space and the backups. The exit code
// is 1 when a check failed; warnings do not fail.
func cmdDoctor(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	cfg, rest, code, ok := loadConfig(args, stdout, stderr)
	if !ok {
		return code
	}
	if len(rest) > 0 {
		fmt.Fprintf(stderr, "ovp-hub doctor: unexpected argument %q\n", rest[0])
		return 2
	}
	r := &report{w: stdout}
	if doctorDataDir(r, cfg) {
		doctorMasterKey(r, cfg)
		doctorDatabase(ctx, r, cfg)
		doctorDisk(r, cfg)
		doctorBackups(r, cfg)
	}
	if r.failed {
		return 1
	}
	return 0
}

func doctorDataDir(r *report, cfg *config.Config) bool {
	const check = "data directory"
	fi, err := os.Stat(cfg.DataDir)
	if err != nil || !fi.IsDir() {
		r.fail(check, "%s does not exist or is not a directory", cfg.DataDir)
		return false
	}
	f, err := os.CreateTemp(cfg.DataDir, ".doctor-*")
	if err != nil {
		r.fail(check, "%s is not writable: %v", cfg.DataDir, err)
		return false
	}
	f.Close()
	os.Remove(f.Name())
	r.ok(check, "%s is writable", cfg.DataDir)
	return true
}

func doctorMasterKey(r *report, cfg *config.Config) {
	const check = "master key"
	keyFile := filepath.Join(cfg.DataDir, "master.key")
	source := "OVP_MASTER_KEY"
	if cfg.MasterKey == "" {
		source = keyFile
		// secret.Open would generate a missing key file; doctor only looks.
		if _, err := os.Stat(keyFile); err != nil {
			r.warn(check, "%s does not exist yet; it is generated on first start", keyFile)
			return
		}
	}
	if _, err := secret.Open(cfg.DataDir, cfg.MasterKey); err != nil {
		r.fail(check, "%v", err)
		return
	}
	r.ok(check, "valid, from %s", source)
}

func doctorDatabase(ctx context.Context, r *report, cfg *config.Config) {
	const check = "database"
	if _, err := os.Stat(cfg.DBPath()); err != nil {
		r.warn(check, "%s does not exist yet; it is created on first start", cfg.DBPath())
		return
	}
	st, err := store.Open(ctx, cfg.DBPath(), clock.Real())
	if err != nil {
		r.fail(check, "cannot open %s: %v", cfg.DBPath(), err)
		return
	}
	defer st.Close()
	version, err := st.SchemaVersion(ctx)
	if err != nil {
		r.fail(check, "cannot read schema version: %v", err)
		return
	}
	problems, err := st.IntegrityCheck(ctx)
	if err != nil {
		r.fail(check, "integrity check did not run: %v", err)
		return
	}
	for _, p := range problems {
		r.fail(check, "integrity: %s", p)
	}
	if len(problems) == 0 {
		r.ok(check, "%s, schema version %d, integrity ok", cfg.DBPath(), version)
	}
}

func doctorDisk(r *report, cfg *config.Config) {
	const check = "disk space"
	free, err := maintenance.DiskFree(cfg.DataDir)
	if err != nil {
		r.warn(check, "cannot determine free space: %v", err)
		return
	}
	freeMB := free >> 20
	if cfg.MinFreeMB > 0 && freeMB < uint64(cfg.MinFreeMB) {
		r.fail(check, "%d MB free, below min_free_mb %d; sample writes are paused", freeMB, cfg.MinFreeMB)
		return
	}
	r.ok(check, "%d MB free (min_free_mb %d)", freeMB, cfg.MinFreeMB)
}

func doctorBackups(r *report, cfg *config.Config) {
	const check = "backups"
	list, err := maintenance.ListBackups(cfg.Backup.Dir)
	if err != nil {
		r.warn(check, "cannot read %s: %v", cfg.Backup.Dir, err)
		return
	}
	if len(list) == 0 {
		r.warn(check, "none in %s", cfg.Backup.Dir)
		return
	}
	r.ok(check, "%d in %s, newest %s", len(list), cfg.Backup.Dir, list[0].Name)
}
```

`doctor` 打开数据库时会像 `serve` 一样执行尚未应用的迁移——它是用同一个 `store.Open` 打开的；对已是最新结构的库这是空操作。

- [ ] **Step 6: 运行测试，确认通过**

Run: `go test ./hub/cmd/ovp-hub/`
Expected: `ok  	github.com/tsix2019/omniviewplus/hub/cmd/ovp-hub`

- [ ] **Step 7: 手动冒烟：静态编译并看版本输出**

Run: `CGO_ENABLED=0 go build -o /tmp/ovp-hub ./hub/cmd/ovp-hub && /tmp/ovp-hub version`
Expected（未注入版本号时）：

```
ovp-hub dev (commit none, built unknown)
OmniViewPlus · Apache-2.0 · https://github.com/tsix2019/omniviewplus
Contact: tsix2019@gmail.com
```

- [ ] **Step 8: 交叉编译检查（三个桌面系统 + 一个 32 位路由器架构）**

Run: `for t in linux/amd64 windows/amd64 darwin/arm64 linux/arm; do GOOS=${t%/*} GOARCH=${t#*/} CGO_ENABLED=0 go build -o /dev/null ./hub/cmd/ovp-hub || echo "FAILED $t"; done`
Expected: 没有输出。

- [ ] **Step 9: 提交**

```bash
git add hub/cmd/ovp-hub
git commit -m "feat(hub): add ovp-hub serve, version, backup and doctor commands"
```

---

### Task 15: 采集端模拟器与负载测试（`internal/sim`）

**Files:**
- Create: `internal/sim/sim.go`
- Create: `internal/sim/cmd/ovp-sim/main.go`
- Test: `internal/sim/load_test.go`

**Interfaces:**
- Consumes：
  - `proto/ovp/v1`（`ovpv1`）：消息类型见计划开头的列表；常量 `ovpv1.Subprotocol`、`ovpv1.ProtocolVersion`、`ovpv1.HeaderEnroll`、`ovpv1.HeaderFingerprint`。
  - `proto/metrics`：`CPUUsage`、`CPUCoreUsage`、`MemUsed`、`MemTotal`、`MemUsage`、`SwapUsed`、`SwapTotal`、`Load1`、`Load5`、`Load15`、`Uptime`、`DiskUsed`、`DiskTotal`、`DiskUsage`、`DiskIOReadBPS`、`DiskIOWriteBPS`、`DiskIOBusy`、`NetRxBPS`、`NetTxBPS`、`NetRxTotal`、`NetTxTotal`、`MaxCPUCores = 64`。
  - `internal/clock`：`clock.Clock`（`Now()`、`NewTicker(d)`）、`clock.Real()`、`clock.NewFake(start)`、`(*Fake).Advance(d)`。
  - `github.com/coder/websocket`：`websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader, Subprotocols})`、`conn.Read(ctx)`、`conn.Write(ctx, websocket.MessageBinary, data)`、`conn.CloseNow()`。
  - 测试和 `ovp-sim` 用到的服务端接口：`store.Open(ctx, path, clk)`、`(*Store).Write(ctx, fn)`、`Reader()`、`Flush(ctx)`、`LatestValue(deviceID, metric, label) (store.Latest, bool)`、`Close()`；`ingest.New(ingest.Options{…})`、`(*Hub).Online(id)`、`(*Hub).Close()`、`ingest.NewToken(ingest.PrefixEnroll) (plain, hash string)`；`maintenance.New(maintenance.Options{…})`、`(*Runner).Tick(ctx, now time.Time) error`。表 `enroll_tokens(name, token_hash, grp, expires_at, max_uses, uses, created_at)`，`max_uses = 0` 表示不限次数。
- Produces：

```go
package sim

type Options struct {
    URL         string // 采集端入口，如 ws://127.0.0.1:4399/ws/agent（用 AgentURL 生成）
    Agents      int    // 模拟的采集端数量
    EnrollToken string // 所有模拟采集端共用的注册令牌
    Cores       int    // 每台的 CPU 核数，默认 4，最多 64
    Disks       int    // 每台的磁盘数，默认 2，最多 26
    NICs        int    // 每台的网卡数，默认 2
    Seed        int64  // 决定机器指纹和数值；同一个 Seed 重跑会连回同一批设备
}
type Stats struct {
    Agents    int    // 拨号成功的数量
    Connected int    // 连接仍然存活的数量
    Reports   uint64 // 已发送的 Report 帧
    Samples   uint64 // 已发送的样本
}
type Fleet struct{ /* … */ }

func AgentURL(hub string) string                       // "http://h:4399" → "ws://h:4399/ws/agent"，https → wss
func Dial(ctx context.Context, o Options) (*Fleet, error)   // 并发拨号；每台完成 Hello → Welcome → Config，再发 Hardware 和 NetInfo
func (f *Fleet) Report(ctx context.Context, collectedAt time.Time) error  // 每台发一帧 Report（age_ms = 0）；不可并发调用
func (f *Fleet) Run(ctx context.Context, clk clock.Clock, interval time.Duration) error  // 立即发一轮，之后每个 interval 一轮，直到 ctx 结束（返回 nil）或出错
func (f *Fleet) SamplesPerReport() int                 // 10 + Cores + 6×Disks + 4×(NICs+1)，默认 38
func (f *Fleet) DeviceIDs() []int64                    // 服务端在 Welcome 里分配的设备 id，按模拟器编号排列
func (f *Fleet) Stats() Stats
func (f *Fleet) Err() error                            // 拨号成功之后出现的第一个连接错误；一切正常时为 nil
func (f *Fleet) Close()
```

每台模拟采集端上报的序列（与真实采集端的指标集一致，规格第 5 节）：`cpu.usage`、每核 `cpu.core.usage`、`mem.used/total/usage`、`swap.used/total`、`load.1/5/15`、`uptime`（共 10 + 核数）；每块磁盘 `disk.used/total/usage`（标签是挂载点）和 `diskio.read_bps/write_bps/busy`（标签是设备名）；每块网卡外加合计（空标签）各有 `net.rx_bps/tx_bps/rx_total/tx_total`。

负载测试的两种规模（规格第 17 节）：

- **CI 缩小版**（`load_test.go`）：50 台、1 秒间隔、模拟 1 分钟。用假时钟，每一轮「发报告 → 等服务端处理完 → 时钟前进 1 秒」，没有任何真实等待。结束后逐项核对：50 台设备、1900 条序列、114000 行原始样本、每台都在线、降采样后每条序列 1 分钟聚合的 `n = 60`。
- **完整版**（手动，`ovp-sim` 命令）：500 台、30 秒间隔、运行 10 分钟，对着真实的 `ovp-hub serve`。

- [ ] **Step 1: 写失败的测试**

`internal/sim/load_test.go`：

```go
package sim_test

import (
	"context"
	"database/sql"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/maintenance"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/internal/sim"
	"github.com/tsix2019/omniviewplus/proto/metrics"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

// t0 is 2027-01-15T08:00:00Z, aligned to a full minute.
const t0 = int64(1_800_000_000_000)

const waitTimeout = 60 * time.Second // upper bound for waits, not a sleep

// rig is a hub (store + ingest) on a fake clock behind a test server.
type rig struct {
	st      *store.Store
	clk     *clock.Fake
	hub     *ingest.Hub
	url     string
	enroll  string
	reports atomic.Int64
	notify  chan struct{}
}

func newRig(t *testing.T) *rig {
	t.Helper()
	ctx := context.Background()
	r := &rig{clk: clock.NewFake(time.UnixMilli(t0)), notify: make(chan struct{}, 1)}
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "ovp.db"), r.clk)
	if err != nil {
		t.Fatal(err)
	}
	r.st = st

	plain, hash := ingest.NewToken(ingest.PrefixEnroll)
	r.enroll = plain
	err = st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO enroll_tokens(name, token_hash, grp, max_uses, created_at) VALUES('sim', ?, 'sim', 0, ?)`, hash, t0)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	r.hub = ingest.New(ingest.Options{
		Store: st, Clock: r.clk, ReportInterval: time.Second, HubVersion: "load-test",
		OnReport: func(int64, int64, []*ovpv1.Sample) {
			r.reports.Add(1)
			select {
			case r.notify <- struct{}{}:
			default:
			}
		},
	})
	srv := httptest.NewServer(r.hub)
	r.url = sim.AgentURL(srv.URL)
	t.Cleanup(func() {
		r.hub.Close()
		srv.Close()
		st.Close()
	})
	return r
}

// waitReports blocks until the hub has handled at least want reports.
func (r *rig) waitReports(t *testing.T, want int64) {
	t.Helper()
	deadline := time.After(waitTimeout)
	for r.reports.Load() < want {
		select {
		case <-r.notify:
		case <-deadline:
			t.Fatalf("hub handled %d reports, want %d", r.reports.Load(), want)
		}
	}
}

func (r *rig) count(t *testing.T, q string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := r.st.Reader().QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatalf("query %q: %v", q, err)
	}
	return n
}

func TestAgentURL(t *testing.T) {
	cases := map[string]string{
		"http://127.0.0.1:4399":    "ws://127.0.0.1:4399/ws/agent",
		"https://hub.example.com/": "wss://hub.example.com/ws/agent",
		"ws://h:1":                 "ws://h:1/ws/agent",
	}
	for in, want := range cases {
		if got := sim.AgentURL(in); got != want {
			t.Errorf("AgentURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDialRejectsBadOptionsAndBadToken(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	for name, o := range map[string]sim.Options{
		"no agents":      {URL: r.url, EnrollToken: r.enroll},
		"no token":       {URL: r.url, Agents: 1},
		"too many cores": {URL: r.url, Agents: 1, EnrollToken: r.enroll, Cores: 65},
	} {
		if _, err := sim.Dial(ctx, o); err == nil {
			t.Errorf("%s: Dial succeeded", name)
		}
	}
	unknown, _ := ingest.NewToken(ingest.PrefixEnroll)
	if _, err := sim.Dial(ctx, sim.Options{URL: r.url, Agents: 2, EnrollToken: unknown}); err == nil {
		t.Fatal("Dial with an unknown enroll token succeeded")
	}
	if n := r.count(t, `SELECT COUNT(*) FROM devices`); n != 0 {
		t.Fatalf("devices = %d after failed dials", n)
	}
}

func TestRunReportsOnEveryTick(t *testing.T) {
	r := newRig(t)
	fleet, err := sim.Dial(context.Background(), sim.Options{URL: r.url, Agents: 3, EnrollToken: r.enroll, Seed: 7})
	if err != nil {
		t.Fatal(err)
	}
	defer fleet.Close()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- fleet.Run(ctx, r.clk, 30*time.Second) }()

	r.waitReports(t, 3) // the first round is sent immediately
	r.clk.Advance(30 * time.Second)
	r.waitReports(t, 6)
	r.clk.Advance(30 * time.Second)
	r.waitReports(t, 9)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run = %v, want nil when its context ends", err)
		}
	case <-time.After(waitTimeout):
		t.Fatal("Run did not return")
	}

	if err := r.st.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	id := fleet.DeviceIDs()[0]
	for _, ts := range []int64{t0, t0 + 30_000, t0 + 60_000} {
		if n := r.count(t, `SELECT COUNT(*) FROM samples_raw r JOIN series s ON s.id = r.series_id
			WHERE s.device_id = ? AND s.metric = ? AND r.ts = ?`, id, metrics.CPUUsage, ts); n != 1 {
			t.Fatalf("cpu.usage rows at %d = %d, want 1", ts, n)
		}
	}
	if st := fleet.Stats(); st.Agents != 3 || st.Connected != 3 || st.Reports != 9 || st.Samples != uint64(9*fleet.SamplesPerReport()) {
		t.Fatalf("stats = %+v", st)
	}
}

func TestSameSeedReconnectsToTheSameDevices(t *testing.T) {
	r := newRig(t)
	o := sim.Options{URL: r.url, Agents: 4, EnrollToken: r.enroll, Seed: 3}
	first, err := sim.Dial(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	ids := first.DeviceIDs()
	first.Close()

	second, err := sim.Dial(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	for i, id := range second.DeviceIDs() {
		if id != ids[i] {
			t.Fatalf("agent %d became device %d, was %d", i, id, ids[i])
		}
	}
	if n := r.count(t, `SELECT COUNT(*) FROM devices`); n != 4 {
		t.Fatalf("devices = %d, want 4", n)
	}
}

// TestLoadFiftyAgentsOneMinute is the CI-sized load test: 50 agents report
// once per simulated second for one simulated minute. Time only moves when
// the test advances the fake clock, so the test never sleeps.
func TestLoadFiftyAgentsOneMinute(t *testing.T) {
	if testing.Short() {
		t.Skip("load test skipped in -short mode")
	}
	const (
		agents = 50
		rounds = 60
	)
	r := newRig(t)
	ctx := context.Background()
	fleet, err := sim.Dial(ctx, sim.Options{URL: r.url, Agents: agents, EnrollToken: r.enroll, Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer fleet.Close()
	perReport := int64(fleet.SamplesPerReport())
	if perReport != 38 {
		t.Fatalf("SamplesPerReport = %d, want 38 with the default shape", perReport)
	}

	for round := 1; round <= rounds; round++ {
		if err := fleet.Report(ctx, r.clk.Now()); err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
		r.waitReports(t, int64(round*agents))
		r.clk.Advance(time.Second)
	}
	if err := r.st.Flush(ctx); err != nil {
		t.Fatal(err)
	}

	if err := fleet.Err(); err != nil {
		t.Fatalf("fleet error: %v", err)
	}
	if st := fleet.Stats(); st.Connected != agents || st.Reports != agents*rounds || st.Samples != uint64(agents*rounds*perReport) {
		t.Fatalf("stats = %+v", st)
	}
	for _, id := range fleet.DeviceIDs() {
		if !r.hub.Online(id) {
			t.Fatalf("device %d is not online", id)
		}
		if got, ok := r.st.LatestValue(id, metrics.CPUUsage, ""); !ok || got.TS != t0+int64(rounds-1)*1000 {
			t.Fatalf("device %d: latest cpu.usage = %+v, %v", id, got, ok)
		}
	}
	checks := []struct {
		query string
		want  int64
	}{
		{`SELECT COUNT(*) FROM devices`, agents},
		{`SELECT COUNT(*) FROM devices WHERE grp = 'sim' AND last_seen = 1800000059000`, agents}, // t0 + 59s
		{`SELECT uses FROM enroll_tokens`, agents},
		{`SELECT COUNT(*) FROM device_inventory`, 2 * agents},
		{`SELECT COUNT(*) FROM series`, agents * perReport},
		{`SELECT COUNT(*) FROM samples_raw`, agents * perReport * rounds},
		{`SELECT COUNT(DISTINCT ts) FROM samples_raw`, rounds},
	}
	for _, c := range checks {
		if got := r.count(t, c.query); got != c.want {
			t.Errorf("%s = %d, want %d", c.query, got, c.want)
		}
	}

	// One maintenance pass turns the finished minute into 1-minute rows.
	m := maintenance.New(maintenance.Options{
		Store: r.st, Clock: r.clk, DataDir: t.TempDir(),
		RetentionRaw: 24 * time.Hour, RetentionM1: 168 * time.Hour, RetentionH1: 8760 * time.Hour,
		RetentionAlerts: 2160 * time.Hour, RetentionAudit: 4320 * time.Hour,
	})
	if err := m.Tick(ctx, r.clk.Now()); err != nil {
		t.Fatalf("maintenance tick: %v", err)
	}
	if got := r.count(t, `SELECT COUNT(*) FROM samples_1m WHERE ts = ? AND n = ?`, t0, rounds); got != agents*perReport {
		t.Fatalf("samples_1m rows with n = %d: %d, want %d", rounds, got, agents*perReport)
	}
	if got := r.count(t, `SELECT COUNT(*) FROM samples_1m`); got != agents*perReport {
		t.Fatalf("samples_1m = %d rows, want %d", got, agents*perReport)
	}
}
```

- [ ] **Step 2: 运行测试，确认失败**

Run: `go test ./internal/sim/`
Expected: 编译失败，输出包含 `undefined: sim.AgentURL`（或 `no non-test Go files`，取决于 Go 版本的报错顺序）。

- [ ] **Step 3: 实现 `internal/sim/sim.go`**

```go
// Package sim simulates a fleet of agents for load tests. It speaks the real
// agent protocol but invents its metric values.
package sim

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/rand"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/metrics"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

const (
	dialParallel = 32 // concurrent handshakes during Dial
	maxDisks     = 26 // device names sda..sdz
)

type Options struct {
	URL         string // agent endpoint, see AgentURL
	Agents      int
	EnrollToken string
	Cores       int // default 4
	Disks       int // default 2
	NICs        int // default 2
	Seed        int64
}

type Stats struct {
	Agents    int
	Connected int
	Reports   uint64
	Samples   uint64
}

// Fleet is a set of connected simulated agents.
type Fleet struct {
	o      Options
	agents []*agent
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	reports atomic.Uint64
	samples atomic.Uint64

	mu  sync.Mutex
	err error
}

type agent struct {
	idx      int
	conn     *websocket.Conn
	deviceID int64
	down     atomic.Bool

	// Value generator state; used by Report only.
	rng     *rand.Rand
	cpu     float64
	rounds  int
	rxTotal []float64
	txTotal []float64
}

// AgentURL turns a hub base URL into the agent WebSocket endpoint.
func AgentURL(hub string) string {
	u := strings.TrimRight(hub, "/")
	switch {
	case strings.HasPrefix(u, "https://"):
		u = "wss://" + strings.TrimPrefix(u, "https://")
	case strings.HasPrefix(u, "http://"):
		u = "ws://" + strings.TrimPrefix(u, "http://")
	}
	return u + "/ws/agent"
}

func (o *Options) normalize() error {
	if o.Cores == 0 {
		o.Cores = 4
	}
	if o.Disks == 0 {
		o.Disks = 2
	}
	if o.NICs == 0 {
		o.NICs = 2
	}
	switch {
	case o.URL == "":
		return errors.New("sim: URL is required")
	case o.Agents < 1:
		return errors.New("sim: Agents must be at least 1")
	case o.EnrollToken == "":
		return errors.New("sim: EnrollToken is required")
	case o.Cores < 1 || o.Cores > metrics.MaxCPUCores:
		return fmt.Errorf("sim: Cores must be 1-%d", metrics.MaxCPUCores)
	case o.Disks < 1 || o.Disks > maxDisks:
		return fmt.Errorf("sim: Disks must be 1-%d", maxDisks)
	case o.NICs < 1:
		return errors.New("sim: NICs must be at least 1")
	}
	return nil
}

// Dial connects all agents. Each one enrolls with the shared enroll token
// and its own fingerprint, waits for Welcome and Config, and sends its
// Hardware and NetInfo. If any agent fails, the others are closed and the
// first error is returned.
func Dial(ctx context.Context, o Options) (*Fleet, error) {
	if err := o.normalize(); err != nil {
		return nil, err
	}
	f := &Fleet{o: o, agents: make([]*agent, o.Agents)}
	f.ctx, f.cancel = context.WithCancel(context.Background())

	var (
		wg       sync.WaitGroup
		sem      = make(chan struct{}, dialParallel)
		errMu    sync.Mutex
		firstErr error
	)
	for i := 0; i < o.Agents; i++ {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			a, err := f.dialOne(ctx, i)
			if err != nil {
				errMu.Lock()
				if firstErr == nil {
					firstErr = fmt.Errorf("sim: agent %d: %w", i, err)
				}
				errMu.Unlock()
				return
			}
			f.agents[i] = a
		}()
	}
	wg.Wait()
	if firstErr != nil {
		f.cancel()
		for _, a := range f.agents {
			if a != nil {
				a.conn.CloseNow()
			}
		}
		return nil, firstErr
	}
	for _, a := range f.agents {
		f.wg.Add(1)
		go f.readLoop(a)
	}
	return f, nil
}

func (f *Fleet) dialOne(ctx context.Context, idx int) (*agent, error) {
	o := f.o
	sum := sha256.Sum256([]byte(fmt.Sprintf("ovp-sim-%d-%d", o.Seed, idx)))
	hdr := http.Header{}
	hdr.Set(ovpv1.HeaderEnroll, o.EnrollToken)
	hdr.Set(ovpv1.HeaderFingerprint, hex.EncodeToString(sum[:]))
	conn, _, err := websocket.Dial(ctx, o.URL, &websocket.DialOptions{
		HTTPHeader: hdr, Subprotocols: []string{ovpv1.Subprotocol}})
	if err != nil {
		return nil, err
	}
	a := &agent{
		idx: idx, conn: conn,
		rng:     rand.New(rand.NewSource(o.Seed*1_000_003 + int64(idx))),
		rxTotal: make([]float64, o.NICs),
		txTotal: make([]float64, o.NICs),
	}
	a.cpu = a.rng.Float64() * 60
	if err := a.handshake(ctx, o); err != nil {
		conn.CloseNow()
		return nil, err
	}
	return a, nil
}

func (a *agent) handshake(ctx context.Context, o Options) error {
	name := fmt.Sprintf("sim-%04d", a.idx)
	err := a.send(ctx, &ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_Hello{Hello: &ovpv1.Hello{
		Protocol: ovpv1.ProtocolVersion, AgentVersion: "0.1.0", InstallType: "binary",
		Hostname: name, Os: "linux", Arch: "amd64", Platform: "simulator", Kernel: "0.0.0", NameHint: name,
	}}})
	if err != nil {
		return err
	}
	m, err := a.recv(ctx)
	if err != nil {
		return fmt.Errorf("waiting for Welcome: %w", err)
	}
	w := m.GetWelcome()
	if w == nil {
		return errors.New("first hub message is not Welcome")
	}
	a.deviceID = w.GetDeviceId()
	if m, err = a.recv(ctx); err != nil {
		return fmt.Errorf("waiting for Config: %w", err)
	}
	if m.GetConfig() == nil {
		return errors.New("second hub message is not Config")
	}

	hw := fmt.Sprintf(`{"host":{"os":"linux","platform":"simulator","platform_version":"1","kernel":"0.0.0","virtualization":"sim"},`+
		`"cpu":{"model":"Simulated CPU","cores":%d,"threads":%d,"mhz":3000},`+
		`"memory":{"total":8589934592,"swap_total":2147483648},"disks":[],"nics":[],`+
		`"board":{"vendor":"sim","product":"sim","bios_version":"0"}}`, o.Cores, o.Cores)
	if err := a.send(ctx, &ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_Hardware{Hardware: &ovpv1.Hardware{Json: []byte(hw)}}}); err != nil {
		return err
	}
	ni := fmt.Sprintf(`{"private_ips":["10.%d.%d.%d"]}`, a.idx>>16&255, a.idx>>8&255, a.idx&255)
	return a.send(ctx, &ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_NetInfo{NetInfo: &ovpv1.NetInfo{Json: []byte(ni)}}})
}

func (a *agent) send(ctx context.Context, m *ovpv1.AgentMessage) error {
	data, err := proto.Marshal(m)
	if err != nil {
		return err
	}
	return a.conn.Write(ctx, websocket.MessageBinary, data)
}

func (a *agent) recv(ctx context.Context) (*ovpv1.HubMessage, error) {
	_, data, err := a.conn.Read(ctx)
	if err != nil {
		return nil, err
	}
	var m ovpv1.HubMessage
	if err := proto.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// readLoop drains hub messages (Config, SetRate, ...) and, as a side effect,
// answers the hub's pings. It ends when the connection does.
func (f *Fleet) readLoop(a *agent) {
	defer f.wg.Done()
	for {
		if _, _, err := a.conn.Read(f.ctx); err != nil {
			a.down.Store(true)
			if f.ctx.Err() == nil {
				f.fail(fmt.Errorf("sim: agent %d (device %d): connection lost: %w", a.idx, a.deviceID, err))
			}
			return
		}
	}
}

func (f *Fleet) fail(err error) {
	f.mu.Lock()
	if f.err == nil {
		f.err = err
	}
	f.mu.Unlock()
}

// Err returns the first connection error since Dial, or nil.
func (f *Fleet) Err() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.err
}

// SamplesPerReport is the number of samples (and series) of each agent.
func (f *Fleet) SamplesPerReport() int {
	return 10 + f.o.Cores + 6*f.o.Disks + 4*(f.o.NICs+1)
}

// DeviceIDs returns the device id the hub assigned to each agent.
func (f *Fleet) DeviceIDs() []int64 {
	ids := make([]int64, len(f.agents))
	for i, a := range f.agents {
		ids[i] = a.deviceID
	}
	return ids
}

func (f *Fleet) Stats() Stats {
	s := Stats{Agents: len(f.agents), Reports: f.reports.Load(), Samples: f.samples.Load()}
	for _, a := range f.agents {
		if !a.down.Load() {
			s.Connected++
		}
	}
	return s
}

// Report sends one Report from every agent. It must not be called
// concurrently with itself.
func (f *Fleet) Report(ctx context.Context, collectedAt time.Time) error {
	ms := collectedAt.UnixMilli()
	for _, a := range f.agents {
		samples := a.nextSamples(f.o)
		err := a.send(ctx, &ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_Report{Report: &ovpv1.Report{
			CollectedAtMs: ms, Samples: samples,
		}}})
		if err != nil {
			err = fmt.Errorf("sim: agent %d (device %d): %w", a.idx, a.deviceID, err)
			f.fail(err)
			return err
		}
		f.reports.Add(1)
		f.samples.Add(uint64(len(samples)))
	}
	return nil
}

// Run reports immediately and then once per interval until ctx ends.
func (f *Fleet) Run(ctx context.Context, clk clock.Clock, interval time.Duration) error {
	t := clk.NewTicker(interval)
	defer t.Stop()
	for {
		if err := f.Report(ctx, clk.Now()); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-t.C():
		}
	}
}

// Close drops all connections and waits for the readers to finish.
func (f *Fleet) Close() {
	f.cancel()
	for _, a := range f.agents {
		a.conn.CloseNow()
	}
	f.wg.Wait()
}

func clampPercent(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

// nextSamples produces one report's worth of plausible values: CPU is a
// random walk, counters only grow.
func (a *agent) nextSamples(o Options) []*ovpv1.Sample {
	r := a.rng
	out := make([]*ovpv1.Sample, 0, 10+o.Cores+6*o.Disks+4*(o.NICs+1))
	add := func(metric, label string, v float64) {
		out = append(out, &ovpv1.Sample{Metric: metric, Label: label, Value: v})
	}
	a.rounds++

	a.cpu = clampPercent(a.cpu + r.Float64()*10 - 5)
	add(metrics.CPUUsage, "", a.cpu)
	for c := 0; c < o.Cores; c++ {
		add(metrics.CPUCoreUsage, strconv.Itoa(c), clampPercent(a.cpu+r.Float64()*20-10))
	}

	const memTotal, swapTotal = float64(8 << 30), float64(2 << 30)
	memUsed := memTotal * (0.3 + 0.4*r.Float64())
	add(metrics.MemUsed, "", memUsed)
	add(metrics.MemTotal, "", memTotal)
	add(metrics.MemUsage, "", memUsed/memTotal*100)
	add(metrics.SwapUsed, "", swapTotal*0.1*r.Float64())
	add(metrics.SwapTotal, "", swapTotal)
	load := a.cpu / 100 * float64(o.Cores)
	add(metrics.Load1, "", load)
	add(metrics.Load5, "", load*0.9)
	add(metrics.Load15, "", load*0.8)
	add(metrics.Uptime, "", float64(a.rounds))

	for d := 0; d < o.Disks; d++ {
		mount := "/"
		if d > 0 {
			mount = "/data" + strconv.Itoa(d)
		}
		const total = float64(512 << 30)
		used := total * (0.2 + 0.02*float64(d))
		add(metrics.DiskUsed, mount, used)
		add(metrics.DiskTotal, mount, total)
		add(metrics.DiskUsage, mount, used/total*100)
		dev := "sd" + string(rune('a'+d))
		add(metrics.DiskIOReadBPS, dev, r.Float64()*5e6)
		add(metrics.DiskIOWriteBPS, dev, r.Float64()*5e6)
		add(metrics.DiskIOBusy, dev, r.Float64()*100)
	}

	var rxSum, txSum, rxAll, txAll float64
	for n := 0; n < o.NICs; n++ {
		name := "eth" + strconv.Itoa(n)
		rx, tx := r.Float64()*1e7, r.Float64()*1e6
		a.rxTotal[n] += rx
		a.txTotal[n] += tx
		add(metrics.NetRxBPS, name, rx)
		add(metrics.NetTxBPS, name, tx)
		add(metrics.NetRxTotal, name, a.rxTotal[n])
		add(metrics.NetTxTotal, name, a.txTotal[n])
		rxSum, txSum = rxSum+rx, txSum+tx
		rxAll, txAll = rxAll+a.rxTotal[n], txAll+a.txTotal[n]
	}
	add(metrics.NetRxBPS, "", rxSum)
	add(metrics.NetTxBPS, "", txSum)
	add(metrics.NetRxTotal, "", rxAll)
	add(metrics.NetTxTotal, "", txAll)
	return out
}
```

- [ ] **Step 4: 运行测试，确认通过**

Run: `go test ./internal/sim/`
Expected: `ok  	github.com/tsix2019/omniviewplus/internal/sim`（负载测试在普通开发机上几秒内完成）

- [ ] **Step 5: 确认 `-short` 会跳过负载测试、竞态检测通过**

Run: `go test -short -v -run TestLoadFiftyAgentsOneMinute ./internal/sim/`
Expected: 输出包含 `--- SKIP: TestLoadFiftyAgentsOneMinute`。

Run: `go test -race ./internal/sim/`
Expected: `ok  	github.com/tsix2019/omniviewplus/internal/sim`（需要 C 编译器；本机没有时跳过，CI 会跑）

- [ ] **Step 6: 实现 `internal/sim/cmd/ovp-sim/main.go`**

```go
// Command ovp-sim runs a fleet of simulated agents against a real hub.
//
//	ovp-sim --hub http://127.0.0.1:4399 --data-dir /var/lib/ovp-hub
//	ovp-sim --hub https://hub.example.com --enroll-token ovp_enr_...
package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/internal/sim"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("ovp-sim", flag.ContinueOnError)
	fs.SetOutput(stderr)
	hub := fs.String("hub", "http://127.0.0.1:4399", "hub base URL")
	enroll := fs.String("enroll-token", "", "enroll token (ovp_enr_...)")
	dataDir := fs.String("data-dir", "", "hub data directory on this machine: create an enroll token directly in its database (local testing only)")
	agents := fs.Int("agents", 500, "number of simulated agents")
	interval := fs.Duration("interval", 30*time.Second, "report interval")
	duration := fs.Duration("duration", 10*time.Minute, "how long to run")
	seed := fs.Int64("seed", 1, "seed for fingerprints and values; the same seed reuses the same devices")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	clk := clock.Real()

	token := *enroll
	if token == "" {
		if *dataDir == "" {
			fmt.Fprintln(stderr, "ovp-sim: --enroll-token or --data-dir is required")
			return 2
		}
		var err error
		if token, err = createEnrollToken(ctx, *dataDir, clk); err != nil {
			fmt.Fprintf(stderr, "ovp-sim: %v\n", err)
			return 1
		}
	}

	fleet, err := sim.Dial(ctx, sim.Options{URL: sim.AgentURL(*hub), Agents: *agents, EnrollToken: token, Seed: *seed})
	if err != nil {
		fmt.Fprintf(stderr, "ovp-sim: %v\n", err)
		return 1
	}
	defer fleet.Close()
	fmt.Fprintf(stdout, "%d agents connected, %d samples per report, reporting every %s for %s\n",
		*agents, fleet.SamplesPerReport(), *interval, *duration)

	runCtx, cancel := context.WithTimeout(ctx, *duration)
	defer cancel()
	err = fleet.Run(runCtx, clk, *interval)
	if err == nil {
		err = fleet.Err()
	}
	st := fleet.Stats()
	fmt.Fprintf(stdout, "reports sent: %d, samples sent: %d, agents still connected: %d of %d\n",
		st.Reports, st.Samples, st.Connected, st.Agents)
	if err != nil {
		fmt.Fprintf(stderr, "ovp-sim: FAILED: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, "ok: no errors")
	return 0
}

// createEnrollToken inserts an enroll token into the hub database in dataDir.
// It works while the hub is running (SQLite WAL allows a second process).
func createEnrollToken(ctx context.Context, dataDir string, clk clock.Clock) (string, error) {
	path := filepath.Join(dataDir, "ovp.db")
	if _, err := os.Stat(path); err != nil {
		return "", fmt.Errorf("no hub database at %s", path)
	}
	st, err := store.Open(ctx, path, clk)
	if err != nil {
		return "", err
	}
	defer st.Close()
	plain, hash := ingest.NewToken(ingest.PrefixEnroll)
	err = st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO enroll_tokens(name, token_hash, grp, max_uses, created_at)
			VALUES('ovp-sim', ?, 'sim', 0, ?)`, hash, clk.Now().UnixMilli())
		return err
	})
	return plain, err
}
```

- [ ] **Step 7: 确认命令可编译、参数检查生效**

Run: `go vet ./internal/sim/... && go run ./internal/sim/cmd/ovp-sim --agents 1; echo "exit=$?"`
Expected:

```
ovp-sim: --enroll-token or --data-dir is required
exit status 2
exit=1
```

（`go run` 把子进程的非零退出码报告为 `exit status 2`，自己以 1 退出。）

- [ ] **Step 8: 全仓库测试**

Run: `go build ./... && go test ./...`
Expected: 所有包 `ok`，没有 `FAIL`。

- [ ] **Step 9: 提交**

```bash
git add internal/sim
git commit -m "test(sim): add agent simulator and CI-sized load test"
```

- [ ] **Step 10（手动，可选，约 11 分钟）: 完整规模的负载测试**

规格第 17 节的完整版：500 台、30 秒间隔、运行 10 分钟无错误。在一个终端启动服务端：

```bash
go build -o /tmp/ovp-hub ./hub/cmd/ovp-hub
/tmp/ovp-hub serve --data-dir /tmp/ovp-load --listen 127.0.0.1:4399 2> /tmp/ovp-load.log
```

在另一个终端运行模拟器（`--data-dir` 让它直接在服务端数据库里建一个注册令牌；注册令牌的管理接口要到计划 4 才有）：

```bash
go run ./internal/sim/cmd/ovp-sim --hub http://127.0.0.1:4399 --data-dir /tmp/ovp-load --agents 500 --interval 30s --duration 10m
```

Expected: 模拟器最后两行是 `reports sent: 10500, samples sent: 399000, agents still connected: 500 of 500` 和 `ok: no errors`，退出码 0。报告数是 500 × 轮数：启动时立即发一轮，之后每 30 秒一轮，第 10 分钟整的那一轮与结束时刻重合，可能发也可能不发，所以 10000（380000 个样本）和 10500 都正常。然后检查服务端日志：

```bash
grep -ciE "SQLITE_BUSY|level=ERROR" /tmp/ovp-load.log
```

Expected: `0`。用 Ctrl-C 停掉服务端后运行 `/tmp/ovp-hub doctor --data-dir /tmp/ovp-load`，应全部是 `[ok]`（`backups` 一行是 `[ok]`，因为服务端启动时做了第一次备份），退出码 0。

---

## 规格澄清

规格没有写明或前后不完全一致的地方，本计划按下面的读法实现。规格本身没有改动。

1. **注册令牌认证每次都下发设备令牌。** 规格只说「新登记时下发」。同一台机器（指纹已登记）再次用注册令牌连接时，采集端手里显然没有可用的设备令牌（重装、状态文件丢失），所以服务端给该设备**轮换**一个新令牌并在 `Welcome.issued_token` 下发，旧令牌随即失效；这种情况不消耗 `max_uses`（它只统计新建的设备），但过期时间照常检查。这样才能满足验收标准第 2 条「同一台机器重复执行不产生重复设备」。
2. **配置的细节。** 8.2 的表没有列命令行参数名，本计划由文件键机械转换（`retention.raw` → `--retention-raw`，`data_dir` → `--data-dir`），另加 `--config`；`OVP_MASTER_KEY` 只能来自环境变量。数据库文件名定为 `<data_dir>/ovp.db`。规格只给了 Linux 和 Docker 的默认数据目录，Windows 取 `%ProgramData%\OmniViewPlus\hub`，macOS 取 `/usr/local/var/ovp-hub`。配置文件里出现未知键时报错而不是忽略。备份文件名里的时间用 UTC。
3. **两个清理触发器。** 8.3 的样本表和探测结果表为了省空间没有外键，删除设备或探测时不会级联到它们。迁移里加了两个触发器（删 `series` 行时删它的样本，删 `probes` 行时删它的结果），表结构本身与 8.3 一致。
4. **降采样进度记在 `settings` 表。** 8.5 说「启动时根据聚合表最大时间戳补算」。只看最大时间戳发现不了迟到的样本（断线补传最多迟到 1 小时），所以进度记在 `settings`（`maint.rollup_1m`、`maint.rollup_1h`、`maint.rollup_probe_1h`），另外：写入路径记录「最早被写入的原始样本时间」，下一轮从那一分钟重算；每次小时聚合都重算最近两个完整小时；进程启动后的第一轮额外回看 1 小时。效果是规格要求的超集，且全部幂等。
5. **探测结果的入库时间。** 规格只规定了样本的换算（收到时间 − `age_ms`）。探测结果自带采集端时钟的 `checked_at_ms`，而采集端时钟不可信。本计划只用它的**差值**：同一份报告里最晚的一条记为「收到时间 − `age_ms`」，其余按与它的差往前推，最多 1 小时。
6. **`Report` 限流允许一次突发。** 6.3 规定每秒最多 2 帧，6.2 第 6 条又要求重连后补发最多 `max(120, 600/间隔秒)` 条缓存的报告。按字面执行 2 帧/秒，补发会被丢弃，与验收标准第 5 条「断网 5 分钟后恢复，历史曲线无缺口」矛盾。本计划的令牌桶长期速率是 2 帧/秒，桶容量 600，容得下一次完整的补发。**计划 2 的采集端补发时不需要自行限速，但两次补发之间（即连续断线重连）要注意桶是按 2 帧/秒回填的。**
7. **「连续超限 30 秒」的定义。** 被丢弃的帧彼此间隔不超过 5 秒算同一段超限；一段持续满 30 秒时以 4029 断开。中间安静超过 5 秒就重新计时。
8. **保留期与磁盘保护的细节。** 配置校验要求 `retention.raw ≥ 2h`、`retention.m1 ≥ 48h`、`retention.h1 ≥ retention.m1`，否则 8.5 的「范围 → 数据源」映射会查到已删除的数据。`probe_results_raw` 沿用 `retention.raw`，`probe_results_1h` 沿用 `retention.h1`（规格没有给探测结果单独的保留期）。磁盘保护触发时，探测结果和样本一样被丢弃，定时备份也暂停（备份本身要占空间）；`last_seen` 照常更新。
9. **网络 I/O 的超时用真实时间。** 「所有依赖时间的逻辑注入时钟」针对的是业务逻辑：时间戳、批量提交、限流、降采样、心跳间隔、备份周期都用 `internal/clock`。握手等待（10 秒）、单次写超时（10 秒）、Pong 等待（10 秒）、关停宽限（5 秒）是套接字的截止时间，用 `context.WithTimeout`；它们只是上限，不影响测试的确定性，测试里也没有任何固定 `sleep`。
10. **凭据无效时先完成 WebSocket 升级再以 4003 关闭。** HTTP 状态码带不了关闭码，而采集端要靠 4003 决定「每 5 分钟才重试一次」。只有查库本身失败时才回 HTTP 503（采集端按普通断线退避重连）。`Hello.protocol` 为 0 视为非法帧（1008），大于 1 才是 4001。
11. **`last_seen` 的更新时机。** 握手成功和每收到一份通过限流的 `Report` 时更新，包括随后因 `age_ms` 超过 1 小时或校验失败被丢弃的报告——设备确实在线。`Hardware`、`NetInfo`、Ping 不更新。
12. **`ovp-hub` 命令的细节。** 第一个参数以 `-` 开头时按 `serve` 处理（`ovp-hub --listen :8080` 可用）。`backup` 和 `doctor` 接受与 `serve` 相同的配置参数，参数要写在位置参数前面。`doctor` 用 `store.Open` 打开数据库，因此会执行未应用的迁移；警告不影响退出码，只有 `[fail]` 才返回 1。`backup <file>` 在目标文件已存在时拒绝覆盖。

## 本计划新增的导出接口

规格第 19 节没有列出、由本计划新增的导出名字。后续计划可以直接使用。

```go
// hub/config（19 节只在 api.Deps 里提到 *config.Config 这个类型）
type Config struct{ … }; type Retention struct{ … }; type Backup struct{ … }; type Update struct{ … }
func Load(args []string, getenv func(string) string) (*Config, []string, error)
func (c *Config) DBPath() string
func (c *Config) SlogLevel() slog.Level
func FlagUsage() string
func ClientIP(r *http.Request, trusted []netip.Prefix) string

// hub/secret（8.7）
type Box struct{ … }
func Open(dataDir string, envKey string) (*Box, error)
func (b *Box) Seal(plaintext []byte) ([]byte, error)
func (b *Box) Unseal(sealed []byte) ([]byte, error)

// hub/store
var ErrClosed, ErrEnrollExpired, ErrEnrollExhausted error
type EnrollParams struct{ EnrollHash, Fingerprint, Name, NewTokenHash string }
type EnrollResult struct{ DeviceID int64; Created bool }
func (s *Store) EnrollTokenUsable(ctx context.Context, enrollHash string) error
func (s *Store) EnrollDevice(ctx context.Context, p EnrollParams) (EnrollResult, error)
func (s *Store) ForgetDevice(deviceID int64)             // 计划 4 删除设备的事务提交后必须调用
func (s *Store) SetSampleWritesPaused(paused bool)
func (s *Store) SampleWritesPaused() bool                // 计划 4 可以在系统状态接口里展示
func (s *Store) TakeRawDirtyMin() (tsMS int64, ok bool)  // 只给 hub/maintenance 用
func NormalizeProbeTimes(rs []*ovpv1.ProbeResult, recvMS int64, ageMS uint32)
func (s *Store) RollupRawTo1m(ctx context.Context, fromMS, toMS int64) error
func (s *Store) Rollup1mTo1h(ctx context.Context, fromMS, toMS int64) error
func (s *Store) RollupProbesTo1h(ctx context.Context, fromMS, toMS int64) error
func (s *Store) DeleteSamplesBefore(ctx context.Context, table string, cutoffMS int64, batch int) (int64, error)
func (s *Store) DeleteResolvedAlertsBefore(ctx context.Context, cutoffMS int64, batch int) (int64, error)
func (s *Store) DeleteAuditBefore(ctx context.Context, cutoffMS int64, batch int) (int64, error)
func (s *Store) VacuumInto(ctx context.Context, file string) error
func (s *Store) IntegrityCheck(ctx context.Context) ([]string, error)
func (s *Store) SchemaVersion(ctx context.Context) (int, error)

// hub/maintenance
type Options struct{ … }; type Runner struct{ … }
func New(o Options) *Runner
func (r *Runner) Tick(ctx context.Context, now time.Time) error
func (r *Runner) Run(ctx context.Context)
func DiskFree(dir string) (uint64, error)

// hub/ingest
const ( PrefixDevice = "ovp_dev_"; PrefixEnroll = "ovp_enr_"; PrefixAPI = "ovp_pat_" )
func (h *Hub) Close()

// internal/sim：Options、Stats、Fleet、AgentURL、Dial 及 Fleet 的方法（见 Task 15）
```

给后续计划的提示：

- **计划 4** 需要自己给 `hub/store` 追加注册令牌、探测、用户等表的访问方法（本计划的测试用原始 SQL 插入这些行）。删除设备后调用 `store.ForgetDevice(id)` 和 `ingest.Disconnect(id, ovpv1.CloseBadToken)`；轮换设备令牌后同样用 `CloseBadToken` 断开。增删改探测后调用 `ingest.PushConfig(deviceID)`。规格 6.2 第 8 条的「有订阅者时每 60 秒 `Boost` 一次」由计划 4 的实时通道驱动，本计划只提供 `Boost`。
- **计划 4、5、7** 在 `hub/cmd/ovp-hub` 的接入点见 Task 14 的表格（`cmd:extend`、`app:fields`、`wire:bus`、`wire:api`、`wire:alert`、`wire:update`）。处理器里读 `r.RemoteAddr` 得到的已经是按 `trusted_proxies` 换算后的客户端地址。
- **计划 2** 注意「规格澄清」第 1、6 条：收到非空的 `Welcome.issued_token` 就要覆盖保存；补发缓存的报告可以连续发送。

## Self-Review

按 writing-plans 技能的清单自查，发现的问题已在上文就地修正。

**1. 规格覆盖**

| 规格 | 任务 |
|---|---|
| 8.2 配置（全部键、优先级、校验） | Task 1 |
| 8.7 密钥 | Task 2 |
| 8.3 表结构与迁移、`Open/Close/Write/Reader` | Task 3 |
| 19 节 `Device` 系列、`SaveInventory`、`GetSetting/SetSetting`；登记事务 | Task 4 |
| 8.4 写入路径（单写协程、1 秒 / 5000 条、序列缓存、每设备 2000 条序列、磁盘保护时丢弃） | Task 3、5 |
| 19 节 `ListProbes`、`AppendProbeResults` | Task 6 |
| 8.5 范围 → 数据源、点数上限、`QueryRange` | Task 7 |
| 8.5 降采样（幂等）、启动补算、分批保留期删除 | Task 8、10 |
| 8.4 磁盘保护；8.6 备份（`Backup`、`ListBackups`、`BackupTo`、定时备份） | Task 9、10 |
| 19 节 `NewToken`、`HashToken`；6.3 每连接限流 | Task 11 |
| 第 6 节两种认证；6.2 第 1、4、9、10 条（Hello/Welcome/Config、心跳、4001、4003、4008）；19 节会话注册表全部方法 | Task 12 |
| 6.2 第 7 条（`age_ms` 换算与丢弃）；6.3 校验与 4029；三个回调；`OnUpgradeResult` | Task 13 |
| 8.1 `serve`、`version`、`backup <file>`、`doctor`；第 11 节 `GET /healthz`；19.1 装配顺序 | Task 14 |
| 第 17 节负载测试（CI 50 台 1 分钟；完整版手动） | Task 15 |
| 第 17 节单元测试：存储（迁移、批量写、降采样幂等、保留期） | Task 3、5、8、10 的测试 |

不在本计划范围内（已在任务说明里指明归属）：REST 接口、认证、SSE、6.2 第 8 条的 Boost 调度（计划 4）；告警与通知（计划 5）；检查更新、`/dl/`、安装脚本、`update` 子命令（计划 7）；`user …` 子命令（计划 4）。6.2 第 2、3、5、6 条是采集端行为（计划 2）。

**2. 占位符扫描**：全文没有 TODO/TBD/「类似 Task N」；每个代码步骤都给出了完整代码，每个运行步骤都给出了命令和预期输出。Task 12 的 `frames.go` 空实现是有意的中间状态，Task 13 给出了整个文件的最终内容。

**3. 类型一致性**（核对后修正的地方）：

- 关闭码、子协议名、心跳间隔、请求头名统一使用计划 1 在 `ovpv1` 里定义的常量（规格 19.1），`hub/ingest` 不再重复定义。
- `version` 输出使用 `meta.VersionText("ovp-hub")`（规格 19.1），不在命令里重新拼字符串。
- `store.AppendProbeResults` 与 `store.NormalizeProbeTimes` 用同一个内部函数算时间，`ingest` 先规范化再入库，回调和数据库里的时间一致（Task 13 的测试覆盖）。
- `maintenance.Options` 的字段名在 Task 10（定义）、Task 14（装配）、Task 15（测试）三处一致；`ingest.Options` 与规格 19 节逐字段一致。
- 测试辅助函数的归属：`hub/store` 的在 `testutil_test.go`（Task 3），`hub/maintenance` 的在 `backup_test.go`（Task 9），`hub/ingest` 的在 `hub_test.go`（Task 12）；使用它们的任务都在 Interfaces 里写明了签名。
