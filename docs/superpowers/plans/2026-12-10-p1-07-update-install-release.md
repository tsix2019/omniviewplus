# 检查更新、安装与发布 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 让 OmniViewPlus 可以被安装、被发布、能自己发现并安全地升级到新版本：GitHub Releases 客户端与签名校验、服务端更新检查与采集端二进制仓库、安装脚本与下载端点、`update` 子命令、部署文件、GoReleaser 与发布流水线、端到端测试。

**Architecture:** `internal/ghrelease` 是 hub 与 agent 共用的 GitHub Releases 客户端，所有下载都先用内置 Ed25519 公钥验证 `SHA256SUMS.sig`，再按 `SHA256SUMS` 校验文件。`hub/update` 负责周期检查（结果写 `settings` 表）、采集端二进制仓库（`<data_dir>/agents/<version>/`）和两条 REST 路由；`hub/installer` 把仓库里的文件经 `/dl/{file}` 提供给 `install.sh` / `install.ps1`。发布由 release-please 打标签、GoReleaser 构建全部压缩包与多架构镜像并在发布前对 `SHA256SUMS` 签名。

**Tech Stack:** Go 1.26（标准库 `crypto/ed25519`、`net/http`、`archive/tar`、`archive/zip`、`embed`）、POSIX sh、PowerShell 5.1+、GoReleaser v2（`dockers_v2`）、release-please-action v5、GitHub Actions、QEMU 用户态。

## Global Constraints

- GitHub 仓库 `tsix2019/omniviewplus`；Go 模块 `github.com/tsix2019/omniviewplus`（仓库根目录单一模块，不用 `go.work`）。
- Go 1.26；`CGO_ENABLED=0`，全部静态编译。
- 环境变量前缀 `OVP_`；默认端口 4399；联系邮箱只在 `proto/meta/meta.go` 定义，其他地方引用 `meta.ContactEmail`。
- 代码标识符、注释、提交信息、日志用英文；提交信息用约定式提交（`feat:`、`fix:`、`docs:`、`ci:`、`build:`、`test:`）。
- Go 依赖白名单：`github.com/coder/websocket`、`github.com/shirou/gopsutil/v4`、`modernc.org/sqlite`、`google.golang.org/protobuf`、`gopkg.in/yaml.v3`、`golang.org/x/sys`、`github.com/getkin/kin-openapi`（仅测试）。**本计划不新增任何 Go 依赖。**
- Node 22 LTS，pnpm 10。
- 依赖方向：`agent/*` 和 `hub/*` 只依赖 `proto/*` 和 `internal/*`，互不依赖。
- 所有依赖时间的逻辑通过 `internal/clock` 注入时钟；测试中不使用固定 `sleep`（端到端测试可以带截止时间轮询）。
- 隐私：检查更新只发一个普通 HTTPS 请求，请求头只带 `User-Agent: OmniViewPlus`，不带任何设备或用户信息；`OVP_UPDATE_CHECK=false` 时完全不发请求。
- 下载的发布文件必须通过 `SHA256SUMS` 校验，且 `SHA256SUMS.sig` 通过内置公钥验证；镜像前缀（`OVP_GITHUB_MIRROR`）只作用于下载地址，不作用于 API 请求，校验规则不变。
- 发布物命名：`ovp-agent_<version>_<os>_<arch>.tar.gz`、`ovp-hub_<version>_<os>_<arch>.tar.gz`（Windows 为 `.zip`）、`SHA256SUMS`、`SHA256SUMS.sig`。`<arch>` 取值：`amd64`、`arm64`、`armv7`、`386`、`riscv64`、`mipsle`、`mips`。
- 服务端只构建 `linux/amd64`、`linux/arm64`、`linux/armv7`、`windows/amd64`、`darwin/amd64`、`darwin/arm64`。
- 镜像：`ghcr.io/tsix2019/omniviewplus-hub`（`linux/amd64`、`linux/arm64`、`linux/arm/v7`）、`ghcr.io/tsix2019/omniviewplus-agent`（另加 `linux/386`、`linux/riscv64`）；基于 `alpine`，用户 10001，`OVP_INSTALL_TYPE=docker`。
- 第 19 节的跨计划签名逐字使用，不得改名或改类型。
- 本计划不改数据库表结构（计划 3 已建好全部表），只使用 `settings` 表。

## 前置条件

计划 1–5 已完成。本计划直接使用下列已存在的接口（规格第 19 节）：

```go
// internal/semver
func Compare(a, b string) int   // -1/0/1; tolerates a leading "v"; pre-releases sort below releases
func Valid(s string) bool

// internal/clock
type Clock interface {
    Now() time.Time
    NewTicker(d time.Duration) Ticker
    After(d time.Duration) <-chan time.Time
}
type Ticker interface { C() <-chan time.Time; Stop() }
func Real() Clock
func NewFake(start time.Time) *Fake
func (f *Fake) Advance(d time.Duration)

// internal/selfupdate
const ( ExitRestart = 10; ExitRolledBack = 11 )
func Replace(newPath, wantVersion string) error
func Pending() bool
func Confirm() error
func Rollback() error

// hub/store
var ErrNotFound = errors.New("store: not found")
func Open(ctx context.Context, path string, clk clock.Clock) (*Store, error)
func (s *Store) Write(ctx context.Context, fn func(tx *sql.Tx) error) error
func (s *Store) CreateDevice(ctx context.Context, name, group, tokenHash, fingerprint string) (int64, error)
func (s *Store) GetDevice(ctx context.Context, id int64) (*Device, error)   // Device has OS, Arch, AgentVersion, InstallType
func (s *Store) UpdateDeviceHello(ctx context.Context, id int64, h *ovpv1.Hello, ip string) error
func (s *Store) GetSetting(ctx context.Context, key string) (string, bool, error)
func (s *Store) SetSetting(ctx context.Context, key, value string) error

// hub/ingest
func New(o Options) *Hub
func (h *Hub) Online(deviceID int64) bool
func (h *Hub) SendUpgrade(deviceID int64, u *ovpv1.Upgrade) bool
func (h *Hub) OnUpgradeResult(fn func(deviceID int64, r *ovpv1.UpgradeResult))
func NewToken(prefix string) (plain string, hash string)

// hub/api
func New(d Deps) *Server
func (s *Server) Handler() http.Handler
func (s *Server) Handle(pattern string, min auth.Role, h HandlerFunc)
type HandlerFunc func(w http.ResponseWriter, r *http.Request) error
func WriteJSON(w http.ResponseWriter, status int, v any)
func Error(status int, code, message string) error
func DecodeJSON(r *http.Request, v any) error
func (s *Server) Audit(r *http.Request, action, target string, detail any)

// proto/meta
const Repo = "tsix2019/omniviewplus"
var Version, Commit, Date string
```

## 文件结构

| 文件 | 职责 |
|---|---|
| `internal/ghrelease/pubkey.go` | 内置 Ed25519 公钥常量（唯一一处） |
| `internal/ghrelease/verify.go` | `VerifySums`、`ParseSums`、签名与密钥生成辅助函数 |
| `internal/ghrelease/testing.go` | `SetPublicKeyForTesting`（测试替换公钥） |
| `internal/ghrelease/client.go` | `Release`、`Client`、`Latest`、`Download`、镜像地址 |
| `internal/ghrelease/asset.go` | 发布物命名（`ArchName`、`ArchiveName`、`BinaryName`）与解包 `Extract` |
| `internal/ghrelease/ghtest/ghtest.go` | 假 GitHub（`httptest`）：发布、签名、篡改、记录请求；供本计划多个包的测试共用 |
| `internal/ghrelease/cmd/relsign/main.go` | 维护者与 CI 工具：`keygen`、`sign`、`verify`、`check` |
| `internal/installtype/installtype.go` | `OVP_INSTALL_TYPE` 判定 |
| `internal/updatecmd/updatecmd.go` | `ovp-hub update` / `ovp-agent update` 的共用流程 |
| `hub/update/repo.go` | 采集端二进制仓库 `<data_dir>/agents/<version>/` |
| `hub/update/service.go` | 周期检查、`settings` 读写、`Status` |
| `hub/update/upgrade.go` | 推送采集端升级的业务逻辑 |
| `hub/update/routes.go` | 两条 REST 路由 |
| `hub/update/startup.go` | 服务端自升级后的确认与回滚 `Settle` |
| `hub/installer/install.sh`、`install.ps1` | 安装脚本模板（`@@HUB_URL@@` 占位符由服务端渲染） |
| `hub/installer/handler.go` | `GET /install.sh`、`GET /install.ps1`、`GET /dl/{file}` |
| `hub/cmd/ovp-hub/update.go`、`agent/cmd/ovp-agent/update.go` | `update` 子命令入口 |
| `proto/openapi.yaml` | 追加两条路由与三个 schema |
| `proto/openapilint/lint_test.go` | 用 kin-openapi 校验整份接口描述（CI 的「OpenAPI 描述校验」） |
| `deploy/Dockerfile.hub`、`Dockerfile.agent`、`docker-compose.yml`、`install-hub.sh`、`ovp-hub.service`、`nginx.conf.example` | 部署文件 |
| `scripts/bundleagent/main.go` | GoReleaser 构建钩子：把各架构采集端按 `/dl/` 文件名收集到 `build/agents/` |
| `scripts/embed-web.sh` | 构建前端并复制到 `hub/webui/dist` |
| `.goreleaser.yaml` | 构建矩阵、压缩包、校验和、签名、镜像 |
| `.github/workflows/ci.yml`（追加）、`release-please.yml`、`release.yml` | 流水线 |
| `release-please-config.json`、`.release-please-manifest.json` | release-please 配置 |
| `docs/maintainers/release-signing.md` | 维护者一次性步骤说明 |
| `internal/e2e/*.go` | 端到端测试（构建标签 `e2e`） |

**本计划定下、其他计划需要知道的约定**（网页面板计划请以此为准）：

- `/dl/` 提供的是**未压缩的采集端二进制**，文件名 `ovp-agent_<version>_<os>_<arch>`（Windows 加 `.exe`），以及 `SHA256SUMS`（每行 `<64 位十六进制><两个空格><文件名>`，按版本升序）。
- `settings` 表：`update.latest` 为不带 `v` 的版本号；`update.checked_at` 为十进制 Unix 毫秒字符串；`update.notes_url` 为发布页地址。从未检查成功时三个键都不存在。
- `POST /api/v1/system/update-check` 成功时返回与 `/system/about` 的 `update` 字段相同结构的对象。
- `POST /api/v1/devices/{id}/upgrade` 请求体 `{"version": "0.2.0"}`（`version` 可省略或为空串，表示服务端可提供的最新版本），成功返回 `202` 与 `{"device_id": 12, "from_version": "0.1.0", "version": "0.2.0"}`。

---

### Task 1: 签名校验与 `relsign` 工具

**Files:**
- Create: `internal/ghrelease/pubkey.go`
- Create: `internal/ghrelease/verify.go`
- Create: `internal/ghrelease/testing.go`
- Create: `internal/ghrelease/cmd/relsign/main.go`
- Test: `internal/ghrelease/verify_test.go`
- Test: `internal/ghrelease/cmd/relsign/main_test.go`

**Interfaces:**
- Consumes: 无（只用标准库）。
- Produces:
  - `const PublicKeyBase64 string`（`pubkey.go`）
  - `func VerifySums(sums, sig []byte) error`（规格第 13 节签名，逐字）
  - `func ParseSums(sums []byte) map[string]string`（文件名 → 小写十六进制 SHA-256）
  - `func GenerateKey() (pubB64, seedB64 string, err error)`
  - `func Sign(seedB64 string, sums []byte) ([]byte, error)`（返回 Base64 签名加换行，即 `SHA256SUMS.sig` 的全部内容）
  - `func PublicFromSeed(seedB64 string) (string, error)`
  - `func PubkeySource(pubB64 string) string`（生成 `pubkey.go` 的完整源码）
  - `func SetPublicKeyForTesting(tb testing.TB, pub ed25519.PublicKey)`
  - 错误变量 `ErrNoKey`、`ErrBadSignature`、`ErrNotListed`、`ErrChecksum`
  - 命令 `go run ./internal/ghrelease/cmd/relsign keygen|sign|verify|check`

格式约定：私钥是 32 字节 Ed25519 种子的标准 Base64；`SHA256SUMS.sig` 是对 `SHA256SUMS` 文件**全部原始字节**的 64 字节签名的标准 Base64，末尾一个换行。内置公钥在维护者生成真实密钥前是 32 个零字节，此时 `VerifySums` 一律返回 `ErrNoKey`（失败即拒绝）。

- [ ] **Step 1: 写失败的测试**

`internal/ghrelease/verify_test.go`：

```go
package ghrelease

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

func testKey(t *testing.T) (seedB64 string) {
	t.Helper()
	pubB64, seedB64, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	pub, err := base64.StdEncoding.DecodeString(pubB64)
	if err != nil {
		t.Fatal(err)
	}
	SetPublicKeyForTesting(t, ed25519.PublicKey(pub))
	return seedB64
}

func TestVerifySumsAcceptsValidSignature(t *testing.T) {
	seed := testKey(t)
	sums := []byte("aa  file-a\nbb  file-b\n")
	sig, err := Sign(seed, sums)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(sig), "\n") {
		t.Fatalf("signature file must end with a newline: %q", sig)
	}
	if err := VerifySums(sums, sig); err != nil {
		t.Fatalf("VerifySums: %v", err)
	}
}

func TestVerifySumsRejectsTamperedSums(t *testing.T) {
	seed := testKey(t)
	sums := []byte("aa  file-a\n")
	sig, _ := Sign(seed, sums)
	if err := VerifySums([]byte("ab  file-a\n"), sig); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("got %v, want ErrBadSignature", err)
	}
}

func TestVerifySumsRejectsBadSignatures(t *testing.T) {
	testKey(t)
	_, otherSeed, _ := GenerateKey()
	sums := []byte("aa  file-a\n")
	wrongKey, _ := Sign(otherSeed, sums)
	for name, sig := range map[string][]byte{
		"wrong key":  wrongKey,
		"not base64": []byte("!!!not base64!!!"),
		"too short":  []byte(base64.StdEncoding.EncodeToString([]byte("short"))),
		"empty":      nil,
	} {
		if err := VerifySums(sums, sig); !errors.Is(err, ErrBadSignature) {
			t.Errorf("%s: got %v, want ErrBadSignature", name, err)
		}
	}
}

func TestVerifySumsFailsClosedWithoutKey(t *testing.T) {
	seed := testKey(t)
	sums := []byte("aa  file-a\n")
	sig, _ := Sign(seed, sums)
	SetPublicKeyForTesting(t, make(ed25519.PublicKey, ed25519.PublicKeySize))
	if err := VerifySums(sums, sig); !errors.Is(err, ErrNoKey) {
		t.Fatalf("got %v, want ErrNoKey", err)
	}
}

func TestParseSums(t *testing.T) {
	h1 := strings.Repeat("a", 64)
	h2 := strings.Repeat("B", 64)
	got := ParseSums([]byte(h1 + "  ovp-agent_0.2.0_linux_amd64.tar.gz\n" +
		h2 + " *ovp-hub_0.2.0_windows_amd64.zip\n" +
		"garbage line\n" +
		"short  name\n\n"))
	if len(got) != 2 {
		t.Fatalf("got %d entries: %v", len(got), got)
	}
	if got["ovp-agent_0.2.0_linux_amd64.tar.gz"] != h1 {
		t.Errorf("agent hash = %q", got["ovp-agent_0.2.0_linux_amd64.tar.gz"])
	}
	if got["ovp-hub_0.2.0_windows_amd64.zip"] != strings.ToLower(h2) {
		t.Errorf("hub hash = %q", got["ovp-hub_0.2.0_windows_amd64.zip"])
	}
}

func TestSignRejectsMalformedKey(t *testing.T) {
	if _, err := Sign("not-a-key", []byte("x")); err == nil {
		t.Fatal("expected an error for a malformed signing key")
	}
}

func TestPublicFromSeedMatchesGenerateKey(t *testing.T) {
	pub, seed, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	got, err := PublicFromSeed(seed)
	if err != nil || got != pub {
		t.Fatalf("PublicFromSeed = %q, %v; want %q", got, err, pub)
	}
}

func TestPubkeySourceContainsKey(t *testing.T) {
	src := PubkeySource("QUJD")
	if !strings.Contains(src, `const PublicKeyBase64 = "QUJD"`) || !strings.HasPrefix(src, "package ghrelease\n") {
		t.Fatalf("unexpected source:\n%s", src)
	}
}
```

`internal/ghrelease/cmd/relsign/main_test.go`：

```go
package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/internal/ghrelease"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestKeygenWritesPubkeyFile(t *testing.T) {
	out := filepath.Join(t.TempDir(), "pubkey.go")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"keygen", "-write", out}, env(nil), &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	src, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), "const PublicKeyBase64 = ") {
		t.Fatalf("pubkey file not written correctly:\n%s", src)
	}
	if !strings.Contains(stdout.String(), "private key (store as the OVP_RELEASE_SIGNING_KEY secret, never commit):") {
		t.Fatalf("stdout must show the private key once:\n%s", stdout.String())
	}
}

func TestSignRequiresKey(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "SHA256SUMS")
	os.WriteFile(in, []byte("aa  f\n"), 0o644)
	var stdout, stderr bytes.Buffer
	code := run([]string{"sign", "-in", in, "-out", in + ".sig"}, env(nil), &stdout, &stderr)
	if code == 0 || !strings.Contains(stderr.String(), "OVP_RELEASE_SIGNING_KEY") {
		t.Fatalf("exit %d, stderr %q", code, stderr.String())
	}
}

func TestSignWritesSignatureFile(t *testing.T) {
	_, seed, err := ghrelease.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	in := filepath.Join(dir, "SHA256SUMS")
	sums := []byte("aa  f\n")
	os.WriteFile(in, sums, 0o644)
	var stdout, stderr bytes.Buffer
	code := run([]string{"sign", "-in", in, "-out", in + ".sig"},
		env(map[string]string{"OVP_RELEASE_SIGNING_KEY": seed}), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	got, err := os.ReadFile(in + ".sig")
	if err != nil {
		t.Fatal(err)
	}
	want, _ := ghrelease.Sign(seed, sums)
	if !bytes.Equal(got, want) {
		t.Fatalf("signature file = %q, want %q", got, want)
	}
}

func TestCheckDetectsKeyMismatch(t *testing.T) {
	_, seed, _ := ghrelease.GenerateKey()
	var stdout, stderr bytes.Buffer
	code := run([]string{"check"}, env(map[string]string{"OVP_RELEASE_SIGNING_KEY": seed}), &stdout, &stderr)
	if code == 0 || !strings.Contains(stderr.String(), "does not match") {
		t.Fatalf("exit %d, stderr %q", code, stderr.String())
	}
}

func TestUnknownCommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"bogus"}, env(nil), &stdout, &stderr); code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/ghrelease/...`
Expected: 编译失败，报 `undefined: GenerateKey`、`undefined: SetPublicKeyForTesting`、`undefined: run` 等。

- [ ] **Step 3: 写实现**

`internal/ghrelease/pubkey.go`：

```go
package ghrelease

// PublicKeyBase64 is the Ed25519 public key that every release's SHA256SUMS
// is signed with. The matching private key exists only as the GitHub Actions
// secret OVP_RELEASE_SIGNING_KEY.
//
// This file is generated. Regenerate it with:
//
//	go run ./internal/ghrelease/cmd/relsign keygen -write internal/ghrelease/pubkey.go
const PublicKeyBase64 = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
```

`internal/ghrelease/verify.go`：

```go
// Package ghrelease is the GitHub Releases client shared by ovp-hub and
// ovp-agent. Everything it downloads is checked against a SHA256SUMS file
// whose Ed25519 signature is verified with the embedded public key.
package ghrelease

import (
	"bufio"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
)

var (
	ErrNoKey        = errors.New("ghrelease: no release public key is embedded in this build")
	ErrBadSignature = errors.New("ghrelease: SHA256SUMS signature is invalid")
	ErrNotListed    = errors.New("ghrelease: file is not listed in SHA256SUMS")
	ErrChecksum     = errors.New("ghrelease: SHA-256 mismatch")
)

var publicKey = mustDecodeKey(PublicKeyBase64)

func mustDecodeKey(s string) ed25519.PublicKey {
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		panic("ghrelease: PublicKeyBase64 is not a base64 Ed25519 public key")
	}
	return ed25519.PublicKey(raw)
}

// VerifySums checks sig (the contents of SHA256SUMS.sig) against sums (the
// exact bytes of SHA256SUMS) using the embedded public key.
func VerifySums(sums, sig []byte) error {
	if bytes.Equal(publicKey, make([]byte, ed25519.PublicKeySize)) {
		return ErrNoKey
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sig)))
	if err != nil || len(raw) != ed25519.SignatureSize {
		return ErrBadSignature
	}
	if !ed25519.Verify(publicKey, sums, raw) {
		return ErrBadSignature
	}
	return nil
}

// ParseSums parses sha256sum-style lines ("<hex>  <name>" or "<hex> *<name>")
// into a map from file name to lowercase hex digest. Malformed lines are skipped.
func ParseSums(sums []byte) map[string]string {
	out := make(map[string]string)
	sc := bufio.NewScanner(bytes.NewReader(sums))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) != 2 || len(f[0]) != 64 {
			continue
		}
		out[strings.TrimPrefix(f[1], "*")] = strings.ToLower(f[0])
	}
	return out
}

// GenerateKey returns a new key pair: the public key and the 32-byte private
// seed, both in standard base64.
func GenerateKey() (pubB64, seedB64 string, err error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	return base64.StdEncoding.EncodeToString(pub), base64.StdEncoding.EncodeToString(priv.Seed()), nil
}

func decodeSeed(seedB64 string) (ed25519.PrivateKey, error) {
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(seedB64))
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, errors.New("ghrelease: signing key must be a base64-encoded 32-byte Ed25519 seed")
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

// Sign returns the contents of SHA256SUMS.sig for sums: the base64 signature
// followed by a newline.
func Sign(seedB64 string, sums []byte) ([]byte, error) {
	priv, err := decodeSeed(seedB64)
	if err != nil {
		return nil, err
	}
	return []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(priv, sums)) + "\n"), nil
}

// PublicFromSeed derives the base64 public key from a base64 private seed.
func PublicFromSeed(seedB64 string) (string, error) {
	priv, err := decodeSeed(seedB64)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(priv.Public().(ed25519.PublicKey)), nil
}

// PubkeySource returns the full source of pubkey.go for the given public key.
func PubkeySource(pubB64 string) string {
	return `package ghrelease

// PublicKeyBase64 is the Ed25519 public key that every release's SHA256SUMS
// is signed with. The matching private key exists only as the GitHub Actions
// secret OVP_RELEASE_SIGNING_KEY.
//
// This file is generated. Regenerate it with:
//
//	go run ./internal/ghrelease/cmd/relsign keygen -write internal/ghrelease/pubkey.go
const PublicKeyBase64 = "` + pubB64 + `"
`
}
```

`internal/ghrelease/testing.go`：

```go
package ghrelease

import (
	"crypto/ed25519"
	"testing"
)

// SetPublicKeyForTesting replaces the embedded public key for the duration of
// a test. It needs a testing.TB so it cannot be called from production code.
func SetPublicKeyForTesting(tb testing.TB, pub ed25519.PublicKey) {
	tb.Helper()
	old := publicKey
	publicKey = pub
	tb.Cleanup(func() { publicKey = old })
}
```

`internal/ghrelease/cmd/relsign/main.go`：

```go
// Command relsign manages the release signing key and signs SHA256SUMS.
//
//	relsign keygen [-write FILE]      generate a key pair; optionally write pubkey.go
//	relsign sign -in FILE -out FILE   sign FILE with $OVP_RELEASE_SIGNING_KEY
//	relsign verify -in FILE -sig FILE verify with the embedded public key
//	relsign check                     confirm $OVP_RELEASE_SIGNING_KEY matches the embedded public key
package main

import (
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/tsix2019/omniviewplus/internal/ghrelease"
)

const keyEnv = "OVP_RELEASE_SIGNING_KEY"

func main() {
	os.Exit(run(os.Args[1:], os.Getenv, os.Stdout, os.Stderr))
}

func run(args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: relsign keygen|sign|verify|check [flags]")
		return 2
	}
	fs := flag.NewFlagSet("relsign "+args[0], flag.ContinueOnError)
	fs.SetOutput(stderr)
	fail := func(err error) int {
		fmt.Fprintln(stderr, "relsign:", err)
		return 1
	}
	switch args[0] {
	case "keygen":
		write := fs.String("write", "", "write the public key to this pubkey.go file")
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		pub, seed, err := ghrelease.GenerateKey()
		if err != nil {
			return fail(err)
		}
		if *write != "" {
			if err := os.WriteFile(*write, []byte(ghrelease.PubkeySource(pub)), 0o644); err != nil {
				return fail(err)
			}
		}
		fmt.Fprintf(stdout, "public key: %s\n", pub)
		fmt.Fprintf(stdout, "private key (store as the %s secret, never commit): %s\n", keyEnv, seed)
		return 0
	case "sign":
		in := fs.String("in", "", "file to sign")
		out := fs.String("out", "", "signature file to write")
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		key := getenv(keyEnv)
		if key == "" {
			return fail(fmt.Errorf("%s is not set", keyEnv))
		}
		data, err := os.ReadFile(*in)
		if err != nil {
			return fail(err)
		}
		sig, err := ghrelease.Sign(key, data)
		if err != nil {
			return fail(err)
		}
		if err := os.WriteFile(*out, sig, 0o644); err != nil {
			return fail(err)
		}
		return 0
	case "verify":
		in := fs.String("in", "", "signed file")
		sigPath := fs.String("sig", "", "signature file")
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		data, err := os.ReadFile(*in)
		if err != nil {
			return fail(err)
		}
		sig, err := os.ReadFile(*sigPath)
		if err != nil {
			return fail(err)
		}
		if err := ghrelease.VerifySums(data, sig); err != nil {
			return fail(err)
		}
		fmt.Fprintln(stdout, "signature OK")
		return 0
	case "check":
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		pub, err := ghrelease.PublicFromSeed(getenv(keyEnv))
		if err != nil {
			return fail(err)
		}
		if pub != ghrelease.PublicKeyBase64 {
			return fail(fmt.Errorf("%s does not match the public key embedded in internal/ghrelease/pubkey.go", keyEnv))
		}
		fmt.Fprintln(stdout, "signing key matches the embedded public key")
		return 0
	default:
		fmt.Fprintf(stderr, "relsign: unknown command %q\n", args[0])
		return 2
	}
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/ghrelease/...`
Expected: `ok  github.com/tsix2019/omniviewplus/internal/ghrelease` 与 `ok  .../internal/ghrelease/cmd/relsign`。

- [ ] **Step 5: 提交**

```bash
git add internal/ghrelease
git commit -m "feat(ghrelease): verify signed SHA256SUMS and add relsign tool"
```

---

### Task 2: 维护者一次性步骤：生成发布签名密钥

> **此任务必须由维护者本人执行或在场确认**：私钥只允许出现在终端的一次输出和 GitHub Actions 机密里，不得写入仓库、日志、聊天记录或任何文件。代理执行到这里时应停下，把下面的命令交给维护者。

**Files:**
- Modify: `internal/ghrelease/pubkey.go`（由工具整体重写）
- Create: `internal/ghrelease/pubkey_test.go`
- Create: `docs/maintainers/release-signing.md`

**Interfaces:**
- Consumes: Task 1 的 `relsign keygen -write`、`relsign check`、`const PublicKeyBase64`。
- Produces: 仓库里真实的 `PublicKeyBase64`；GitHub Actions 机密 `OVP_RELEASE_SIGNING_KEY`（Task 19 的 `release.yml` 使用）和 `RELEASE_PLEASE_TOKEN`（Task 19 的 `release-please.yml` 使用）。

- [ ] **Step 1: 写失败的守卫测试**

`internal/ghrelease/pubkey_test.go`：

```go
package ghrelease

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"testing"
)

// Guards against shipping a build that cannot verify any release.
func TestEmbeddedPublicKeyIsSet(t *testing.T) {
	raw, err := base64.StdEncoding.DecodeString(PublicKeyBase64)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		t.Fatalf("PublicKeyBase64 is not a valid Ed25519 public key: %v", err)
	}
	if bytes.Equal(raw, make([]byte, ed25519.PublicKeySize)) {
		t.Fatal("PublicKeyBase64 is still the all-zero placeholder; run: go run ./internal/ghrelease/cmd/relsign keygen -write internal/ghrelease/pubkey.go")
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/ghrelease/ -run TestEmbeddedPublicKeyIsSet`
Expected: FAIL，信息含 `PublicKeyBase64 is still the all-zero placeholder`。

- [ ] **Step 3: 维护者生成密钥**

在维护者自己的终端运行（不要重定向输出到文件）：

```bash
go run ./internal/ghrelease/cmd/relsign keygen -write internal/ghrelease/pubkey.go
```

Expected 输出两行：

```
public key: <44 个字符的 Base64>
private key (store as the OVP_RELEASE_SIGNING_KEY secret, never commit): <44 个字符的 Base64>
```

- [ ] **Step 4: 维护者把私钥存为机密**

把上一步 `private key` 冒号后的那串字符存入仓库机密（任选一种方式）：

```bash
gh secret set OVP_RELEASE_SIGNING_KEY --repo tsix2019/omniviewplus
# 在提示处粘贴私钥后回车
```

或在网页 `Settings → Secrets and variables → Actions → New repository secret` 中新建，名称 `OVP_RELEASE_SIGNING_KEY`。另在自己的密码管理器里保存一份离线备份。然后清空终端回滚缓冲。

同时创建 release-please 用的令牌：在 GitHub 新建一个只授权本仓库的细粒度个人访问令牌（权限 `Contents: Read and write`、`Pull requests: Read and write`、`Issues: Read and write`），存为机密 `RELEASE_PLEASE_TOKEN`。需要它是因为用默认 `GITHUB_TOKEN` 创建的标签不会触发其他工作流，`release.yml` 就不会运行。

- [ ] **Step 5: 写维护者文档**

`docs/maintainers/release-signing.md`：

````markdown
# Release signing

Every release ships `SHA256SUMS` and `SHA256SUMS.sig`. `ovp-hub` and `ovp-agent`
refuse any downloaded release file unless the signature verifies against the
Ed25519 public key embedded in `internal/ghrelease/pubkey.go` and the file's
SHA-256 matches the signed list.

## Secrets

| Secret | Used by | What it is |
|---|---|---|
| `OVP_RELEASE_SIGNING_KEY` | `.github/workflows/release.yml` | Base64 of the 32-byte Ed25519 private seed |
| `RELEASE_PLEASE_TOKEN` | `.github/workflows/release-please.yml` | Fine-grained PAT (contents, pull requests, issues: read/write) so that tags created by release-please trigger `release.yml` |

The private key exists only in the GitHub Actions secret and in the
maintainer's offline backup. It is never committed.

## One-time setup

```bash
go run ./internal/ghrelease/cmd/relsign keygen -write internal/ghrelease/pubkey.go
gh secret set OVP_RELEASE_SIGNING_KEY --repo tsix2019/omniviewplus   # paste the private key
git add internal/ghrelease/pubkey.go && git commit -m "build: embed release signing public key"
```

## Checking that the secret matches the repository

```bash
OVP_RELEASE_SIGNING_KEY=<private key> go run ./internal/ghrelease/cmd/relsign check
```

`release.yml` runs the same check before building, so a mismatch fails the
release before anything is published.

## Rotating the key

Installed versions only trust the key they were built with. To rotate:

1. Publish one more release signed with the **old** key whose `pubkey.go`
   already contains the **new** public key.
2. After users have upgraded to it, replace the secret with the new private key.

Versions older than step 1 cannot self-update across the rotation and must be
reinstalled.

## If the private key leaks

Rotate immediately as above, delete the affected release assets, and publish
a security advisory. Contact: tsix2019@gmail.com.
````

- [ ] **Step 6: 运行测试确认通过**

Run: `go test ./internal/ghrelease/...`
Expected: 全部 PASS（`TestEmbeddedPublicKeyIsSet` 通过；Task 1 的测试不受影响，因为它们用 `SetPublicKeyForTesting` 替换公钥）。

- [ ] **Step 7: 提交**

先确认暂存区没有私钥：`git diff --cached | grep -c "private key"` 应输出 `0`。

```bash
git add internal/ghrelease/pubkey.go internal/ghrelease/pubkey_test.go docs/maintainers/release-signing.md
git commit -m "build: embed release signing public key and document key handling"
```

---

### Task 3: `Client.Latest` 与假 GitHub 测试服务器

**Files:**
- Create: `internal/ghrelease/client.go`
- Create: `internal/ghrelease/ghtest/ghtest.go`
- Test: `internal/ghrelease/client_test.go`

**Interfaces:**
- Consumes: Task 1 的 `SetPublicKeyForTesting`；`semver.Valid(s string) bool`。
- Produces（规格第 13 节，逐字）：

```go
type Release struct {
    Version  string            // without the "v" prefix
    NotesURL string
    Assets   map[string]string // file name -> download URL
}
type Client struct {
    Repo   string        // meta.Repo
    Mirror string        // OVP_GITHUB_MIRROR, may be empty
    HTTP   *http.Client
}
func (c *Client) Latest(ctx context.Context) (*Release, error)
var ErrNoRelease = errors.New("ghrelease: no published release")
```

- Produces（测试辅助包 `internal/ghrelease/ghtest`，后续任务的测试都用它）：

```go
type Request struct{ Host, Path string; Header http.Header }
func New(tb testing.TB, repo string) *Server          // also installs a fresh test public key
func (s *Server) Publish(version string, assets map[string][]byte)   // builds and signs SHA256SUMS, makes it the latest release
func (s *Server) Replace(name string, data []byte)    // overwrite or add a file WITHOUT re-signing
func (s *Server) SetAPIStatus(code int)               // make the API answer with this status (0 = normal)
func (s *Server) Requests() []Request
func (s *Server) Client() *http.Client                // routes every request (API, github.com, mirrors) to the fake
func TarGz(files map[string][]byte) []byte
func Zip(files map[string][]byte) []byte
```

GitHub 接口事实（已对照官方文档 `GET /repos/{owner}/{repo}/releases/latest`）：返回最近一个非草稿、非预发布的发布；响应字段用到 `tag_name`、`html_url`、`assets[].name`、`assets[].browser_download_url`；没有发布时返回 404。

- [ ] **Step 1: 写测试辅助包**

`internal/ghrelease/ghtest/ghtest.go`：

```go
// Package ghtest is a fake GitHub for tests: a releases API, release assets
// and a download mirror, all served by one httptest server.
package ghtest

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/tsix2019/omniviewplus/internal/ghrelease"
)

// Request records one request as the fake saw it. Host is the host the client
// originally asked for (api.github.com, github.com or a mirror host).
type Request struct {
	Host   string
	Path   string
	Header http.Header
}

type Server struct {
	tb   testing.TB
	srv  *httptest.Server
	priv ed25519.PrivateKey
	repo string

	mu        sync.Mutex
	version   string
	assets    map[string][]byte
	apiStatus int
	reqs      []Request
}

// New starts a fake GitHub for repo ("owner/name") and makes ghrelease trust
// its signing key for the duration of the test.
func New(tb testing.TB, repo string) *Server {
	tb.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		tb.Fatal(err)
	}
	ghrelease.SetPublicKeyForTesting(tb, pub)
	s := &Server{tb: tb, priv: priv, repo: repo, assets: map[string][]byte{}}
	s.srv = httptest.NewServer(http.HandlerFunc(s.serve))
	tb.Cleanup(s.srv.Close)
	return s
}

// Publish makes version the latest release with the given assets plus a
// correctly signed SHA256SUMS and SHA256SUMS.sig.
func (s *Server) Publish(version string, assets map[string][]byte) {
	names := make([]string, 0, len(assets))
	for n := range assets {
		names = append(names, n)
	}
	sort.Strings(names)
	var sums bytes.Buffer
	for _, n := range names {
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(assets[n]), n)
	}
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(s.priv, sums.Bytes())) + "\n"

	s.mu.Lock()
	defer s.mu.Unlock()
	s.version = version
	s.assets = map[string][]byte{"SHA256SUMS": sums.Bytes(), "SHA256SUMS.sig": []byte(sig)}
	for n, d := range assets {
		s.assets[n] = d
	}
}

// Replace overwrites (or adds) a release file without re-signing, to simulate
// tampering or a file missing from SHA256SUMS.
func (s *Server) Replace(name string, data []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.assets[name] = data
}

func (s *Server) SetAPIStatus(code int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.apiStatus = code
}

func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.reqs...)
}

// Client returns an HTTP client whose every request lands on the fake,
// whatever host it was addressed to.
func (s *Server) Client() *http.Client {
	target, err := url.Parse(s.srv.URL)
	if err != nil {
		s.tb.Fatal(err)
	}
	return &http.Client{Transport: rewrite{target: target}}
}

type rewrite struct{ target *url.URL }

func (rt rewrite) RoundTrip(req *http.Request) (*http.Response, error) {
	r2 := req.Clone(req.Context())
	r2.URL = &url.URL{Scheme: rt.target.Scheme, Host: rt.target.Host, Path: "/" + req.URL.Host + req.URL.Path}
	r2.Host = ""
	return http.DefaultTransport.RoundTrip(r2)
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	host, rest, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	rest = "/" + rest

	s.mu.Lock()
	s.reqs = append(s.reqs, Request{Host: host, Path: rest, Header: r.Header.Clone()})
	version, status := s.version, s.apiStatus
	s.mu.Unlock()

	downloadPrefix := "/" + s.repo + "/releases/download/v" + version + "/"
	switch {
	case host == "api.github.com" && rest == "/repos/"+s.repo+"/releases/latest":
		if status != 0 {
			w.WriteHeader(status)
			return
		}
		if version == "" {
			http.NotFound(w, r)
			return
		}
		s.writeLatest(w, version)
	case host == "github.com" && strings.HasPrefix(rest, downloadPrefix):
		s.writeAsset(w, r, strings.TrimPrefix(rest, downloadPrefix))
	case strings.HasPrefix(rest, "/https://github.com"+downloadPrefix): // any mirror host
		s.writeAsset(w, r, strings.TrimPrefix(rest, "/https://github.com"+downloadPrefix))
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) writeLatest(w http.ResponseWriter, version string) {
	type asset struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	}
	body := struct {
		TagName    string  `json:"tag_name"`
		HTMLURL    string  `json:"html_url"`
		Draft      bool    `json:"draft"`
		Prerelease bool    `json:"prerelease"`
		Assets     []asset `json:"assets"`
	}{
		TagName: "v" + version,
		HTMLURL: "https://github.com/" + s.repo + "/releases/tag/v" + version,
	}
	s.mu.Lock()
	for n := range s.assets {
		body.Assets = append(body.Assets, asset{
			Name: n,
			URL:  "https://github.com/" + s.repo + "/releases/download/v" + version + "/" + n,
		})
	}
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(body)
}

func (s *Server) writeAsset(w http.ResponseWriter, r *http.Request, name string) {
	s.mu.Lock()
	data, ok := s.assets[name]
	s.mu.Unlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Write(data)
}

// TarGz builds a .tar.gz archive. Files are stored with mode 0755.
func TarGz(files map[string][]byte) []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, name := range sortedKeys(files) {
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(files[name])), Typeflag: tar.TypeReg})
		tw.Write(files[name])
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

// Zip builds a .zip archive.
func Zip(files map[string][]byte) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, name := range sortedKeys(files) {
		f, _ := zw.Create(name)
		f.Write(files[name])
	}
	zw.Close()
	return buf.Bytes()
}

func sortedKeys(m map[string][]byte) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
```

- [ ] **Step 2: 写失败的测试**

`internal/ghrelease/client_test.go`（外部测试包，避免与 `ghtest` 形成导入环）：

```go
package ghrelease_test

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"testing"

	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/ghrelease/ghtest"
)

const repo = "tsix2019/omniviewplus"

func newClient(gh *ghtest.Server, mirror string) *ghrelease.Client {
	return &ghrelease.Client{Repo: repo, Mirror: mirror, HTTP: gh.Client()}
}

func TestLatestReturnsReleaseWithoutVPrefix(t *testing.T) {
	gh := ghtest.New(t, repo)
	gh.Publish("0.2.0", map[string][]byte{"ovp-agent_0.2.0_linux_amd64.tar.gz": []byte("x")})

	rel, err := newClient(gh, "").Latest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if rel.Version != "0.2.0" {
		t.Errorf("Version = %q, want 0.2.0", rel.Version)
	}
	if rel.NotesURL != "https://github.com/tsix2019/omniviewplus/releases/tag/v0.2.0" {
		t.Errorf("NotesURL = %q", rel.NotesURL)
	}
	want := "https://github.com/tsix2019/omniviewplus/releases/download/v0.2.0/ovp-agent_0.2.0_linux_amd64.tar.gz"
	if rel.Assets["ovp-agent_0.2.0_linux_amd64.tar.gz"] != want {
		t.Errorf("asset URL = %q", rel.Assets["ovp-agent_0.2.0_linux_amd64.tar.gz"])
	}
	if _, ok := rel.Assets["SHA256SUMS.sig"]; !ok {
		t.Error("SHA256SUMS.sig missing from Assets")
	}
}

// Privacy: an update check carries no identifying information.
func TestLatestSendsOnlyUserAgent(t *testing.T) {
	gh := ghtest.New(t, repo)
	gh.Publish("0.2.0", nil)
	if _, err := newClient(gh, "").Latest(context.Background()); err != nil {
		t.Fatal(err)
	}
	reqs := gh.Requests()
	if len(reqs) != 1 {
		t.Fatalf("got %d requests, want 1", len(reqs))
	}
	if ua := reqs[0].Header.Get("User-Agent"); ua != "OmniViewPlus" {
		t.Errorf("User-Agent = %q, want OmniViewPlus", ua)
	}
	var names []string
	for k := range reqs[0].Header {
		names = append(names, http.CanonicalHeaderKey(k))
	}
	sort.Strings(names)
	for _, n := range names {
		if n != "User-Agent" && n != "Accept-Encoding" {
			t.Errorf("unexpected request header %q", n)
		}
	}
}

func TestLatestNeverUsesMirrorForAPI(t *testing.T) {
	gh := ghtest.New(t, repo)
	gh.Publish("0.2.0", nil)
	if _, err := newClient(gh, "https://mirror.example").Latest(context.Background()); err != nil {
		t.Fatal(err)
	}
	if host := gh.Requests()[0].Host; host != "api.github.com" {
		t.Errorf("API request went to %q, want api.github.com", host)
	}
}

func TestLatestErrors(t *testing.T) {
	gh := ghtest.New(t, repo)
	c := newClient(gh, "")

	if _, err := c.Latest(context.Background()); !errors.Is(err, ghrelease.ErrNoRelease) {
		t.Errorf("no release: got %v, want ErrNoRelease", err)
	}

	gh.Publish("0.2.0", nil)
	gh.SetAPIStatus(http.StatusForbidden) // e.g. rate limited
	if _, err := c.Latest(context.Background()); err == nil || errors.Is(err, ghrelease.ErrNoRelease) {
		t.Errorf("403: got %v, want a generic error", err)
	}

	gh.SetAPIStatus(0)
	gh.Publish("not-a-version", nil)
	if _, err := c.Latest(context.Background()); err == nil {
		t.Error("invalid tag: expected an error")
	}
}
```

- [ ] **Step 3: 运行测试确认失败**

Run: `go test ./internal/ghrelease/...`
Expected: 编译失败，`undefined: ghrelease.Client`、`undefined: ghrelease.ErrNoRelease`。

- [ ] **Step 4: 写实现**

`internal/ghrelease/client.go`：

```go
package ghrelease

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/tsix2019/omniviewplus/internal/semver"
)

const (
	apiBase    = "https://api.github.com"
	userAgent  = "OmniViewPlus"
	maxAPIBody = 4 << 20
)

var ErrNoRelease = errors.New("ghrelease: no published release")

type Release struct {
	Version  string            // without the "v" prefix
	NotesURL string
	Assets   map[string]string // file name -> download URL
}

type Client struct {
	Repo   string // meta.Repo
	Mirror string // OVP_GITHUB_MIRROR, may be empty
	HTTP   *http.Client
}

func (c *Client) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

// get sends a GET that carries nothing but a fixed User-Agent.
func (c *Client) get(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	return c.client().Do(req)
}

// Latest returns the newest non-draft, non-prerelease release. The API is
// always contacted directly; the mirror only applies to downloads.
func (c *Client) Latest(ctx context.Context) (*Release, error) {
	resp, err := c.get(ctx, apiBase+"/repos/"+c.Repo+"/releases/latest")
	if err != nil {
		return nil, fmt.Errorf("ghrelease: query latest release: %w", err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, ErrNoRelease
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("ghrelease: GitHub API returned %s", resp.Status)
	}
	var body struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
		Assets  []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxAPIBody)).Decode(&body); err != nil {
		return nil, fmt.Errorf("ghrelease: decode latest release: %w", err)
	}
	version := strings.TrimPrefix(body.TagName, "v")
	if !semver.Valid(version) {
		return nil, fmt.Errorf("ghrelease: latest release has an invalid tag %q", body.TagName)
	}
	rel := &Release{Version: version, NotesURL: body.HTMLURL, Assets: make(map[string]string, len(body.Assets))}
	for _, a := range body.Assets {
		rel.Assets[a.Name] = a.URL
	}
	return rel, nil
}
```

- [ ] **Step 5: 运行测试确认通过**

Run: `go test ./internal/ghrelease/...`
Expected: 全部 PASS。

- [ ] **Step 6: 提交**

```bash
git add internal/ghrelease
git commit -m "feat(ghrelease): query the latest GitHub release without identifying headers"
```

---

### Task 4: `Client.Download`（验签、校验、镜像）

**Files:**
- Modify: `internal/ghrelease/client.go`（追加）
- Test: `internal/ghrelease/download_test.go`

**Interfaces:**
- Consumes: Task 1 的 `VerifySums`、`ParseSums`、`ErrBadSignature`、`ErrNotListed`、`ErrChecksum`；Task 3 的 `Client`、`Release`、`(*Client).get`、`ghtest`。
- Produces: `func (c *Client) Download(ctx context.Context, rel *Release, asset, dst string) error`（规格第 13 节，逐字）。行为：先下载并验证 `SHA256SUMS` 与 `SHA256SUMS.sig`，验证失败时**不下载** asset；下载到 `dst + ".part"`，SHA-256 相符后才改名为 `dst`，否则删除临时文件并返回 `ErrChecksum`。`Mirror` 非空时下载地址为 `<mirror>/<原始地址>`。

- [ ] **Step 1: 写失败的测试**

`internal/ghrelease/download_test.go`：

```go
package ghrelease_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/ghrelease/ghtest"
)

const assetName = "ovp-agent_0.2.0_linux_amd64.tar.gz"

func published(t *testing.T) (*ghtest.Server, *ghrelease.Client, *ghrelease.Release) {
	t.Helper()
	gh := ghtest.New(t, repo)
	gh.Publish("0.2.0", map[string][]byte{assetName: []byte("genuine payload")})
	c := newClient(gh, "")
	rel, err := c.Latest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return gh, c, rel
}

func assertNoFiles(t *testing.T, dst string) {
	t.Helper()
	for _, p := range []string{dst, dst + ".part"} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s must not exist after a failed download", p)
		}
	}
}

func requested(gh *ghtest.Server, suffix string) bool {
	for _, r := range gh.Requests() {
		if strings.HasSuffix(r.Path, suffix) {
			return true
		}
	}
	return false
}

func TestDownloadVerifiedAsset(t *testing.T) {
	_, c, rel := published(t)
	dst := filepath.Join(t.TempDir(), assetName)
	if err := c.Download(context.Background(), rel, assetName, dst); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(dst)
	if err != nil || string(got) != "genuine payload" {
		t.Fatalf("content = %q, err = %v", got, err)
	}
	if _, err := os.Stat(dst + ".part"); !os.IsNotExist(err) {
		t.Error(".part file left behind")
	}
}

func TestDownloadRejectsTamperedAsset(t *testing.T) {
	gh, c, rel := published(t)
	gh.Replace(assetName, []byte("malicious payload"))
	dst := filepath.Join(t.TempDir(), assetName)
	err := c.Download(context.Background(), rel, assetName, dst)
	if !errors.Is(err, ghrelease.ErrChecksum) {
		t.Fatalf("got %v, want ErrChecksum", err)
	}
	assertNoFiles(t, dst)
}

func TestDownloadRejectsBadSignatureBeforeFetchingAsset(t *testing.T) {
	gh, c, rel := published(t)
	gh.Replace("SHA256SUMS.sig", []byte("AAAA\n"))
	dst := filepath.Join(t.TempDir(), assetName)
	err := c.Download(context.Background(), rel, assetName, dst)
	if !errors.Is(err, ghrelease.ErrBadSignature) {
		t.Fatalf("got %v, want ErrBadSignature", err)
	}
	assertNoFiles(t, dst)
	if requested(gh, "/"+assetName) {
		t.Error("asset was downloaded although the signature is invalid")
	}
}

func TestDownloadRejectsTamperedSums(t *testing.T) {
	gh, c, rel := published(t)
	// An attacker who swaps the payload and rewrites SHA256SUMS still cannot sign it.
	gh.Replace(assetName, []byte("malicious payload"))
	gh.Replace("SHA256SUMS", []byte("7d0bc4b6b8a1a4bc7d3a3f1f2f4f26a1d2b1d5a8a4f7c1a2b3c4d5e6f7a8b9c0  "+assetName+"\n"))
	dst := filepath.Join(t.TempDir(), assetName)
	if err := c.Download(context.Background(), rel, assetName, dst); !errors.Is(err, ghrelease.ErrBadSignature) {
		t.Fatalf("got %v, want ErrBadSignature", err)
	}
	assertNoFiles(t, dst)
}

func TestDownloadRejectsUnlistedAsset(t *testing.T) {
	gh, c, _ := published(t)
	gh.Replace("extra.bin", []byte("not in SHA256SUMS"))
	rel, err := c.Latest(context.Background()) // refresh so extra.bin is among the assets
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "extra.bin")
	if err := c.Download(context.Background(), rel, "extra.bin", dst); !errors.Is(err, ghrelease.ErrNotListed) {
		t.Fatalf("got %v, want ErrNotListed", err)
	}
	assertNoFiles(t, dst)
}

func TestDownloadUnknownAsset(t *testing.T) {
	_, c, rel := published(t)
	if err := c.Download(context.Background(), rel, "nope.tar.gz", filepath.Join(t.TempDir(), "x")); err == nil {
		t.Fatal("expected an error for an asset the release does not have")
	}
}

func TestDownloadThroughMirrorStillVerifies(t *testing.T) {
	gh := ghtest.New(t, repo)
	gh.Publish("0.2.0", map[string][]byte{assetName: []byte("genuine payload")})
	c := newClient(gh, "https://mirror.example/") // trailing slash must be tolerated
	rel, err := c.Latest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), assetName)
	if err := c.Download(context.Background(), rel, assetName, dst); err != nil {
		t.Fatal(err)
	}
	for _, r := range gh.Requests()[1:] { // everything after the API call
		if r.Host != "mirror.example" {
			t.Errorf("download request went to %q, want mirror.example", r.Host)
		}
		if ua := r.Header.Get("User-Agent"); ua != "OmniViewPlus" {
			t.Errorf("User-Agent = %q", ua)
		}
	}

	gh.Replace(assetName, []byte("malicious payload"))
	if err := c.Download(context.Background(), rel, assetName, dst+"2"); !errors.Is(err, ghrelease.ErrChecksum) {
		t.Fatalf("mirror must not weaken verification: got %v", err)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/ghrelease/ -run TestDownload`
Expected: 编译失败，`c.Download undefined`。

- [ ] **Step 3: 写实现**

在 `internal/ghrelease/client.go` 的 import 中加入 `"crypto/sha256"`、`"encoding/hex"`、`"os"`，在常量块中加入：

```go
	maxSumsBody  = 1 << 20
	maxAssetBody = 1 << 30
```

并在文件末尾追加：

```go
// downloadURL applies the mirror prefix: "<mirror>/<original URL>".
func (c *Client) downloadURL(orig string) string {
	if c.Mirror == "" {
		return orig
	}
	return strings.TrimRight(c.Mirror, "/") + "/" + orig
}

func (c *Client) fetchSmall(ctx context.Context, rel *Release, name string) ([]byte, error) {
	orig, ok := rel.Assets[name]
	if !ok {
		return nil, fmt.Errorf("ghrelease: release %s has no %s", rel.Version, name)
	}
	resp, err := c.get(ctx, c.downloadURL(orig))
	if err != nil {
		return nil, fmt.Errorf("ghrelease: download %s: %w", name, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ghrelease: download %s: %s", name, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxSumsBody))
}

// Download fetches asset into dst. It first verifies SHA256SUMS against the
// embedded public key, then checks the downloaded file against it. dst only
// appears once the file is verified.
func (c *Client) Download(ctx context.Context, rel *Release, asset, dst string) error {
	orig, ok := rel.Assets[asset]
	if !ok {
		return fmt.Errorf("ghrelease: release %s has no asset %q", rel.Version, asset)
	}
	sums, err := c.fetchSmall(ctx, rel, "SHA256SUMS")
	if err != nil {
		return err
	}
	sig, err := c.fetchSmall(ctx, rel, "SHA256SUMS.sig")
	if err != nil {
		return err
	}
	if err := VerifySums(sums, sig); err != nil {
		return err
	}
	want, ok := ParseSums(sums)[asset]
	if !ok {
		return fmt.Errorf("%w: %s", ErrNotListed, asset)
	}

	resp, err := c.get(ctx, c.downloadURL(orig))
	if err != nil {
		return fmt.Errorf("ghrelease: download %s: %w", asset, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("ghrelease: download %s: %s", asset, resp.Status)
	}

	tmp := dst + ".part"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	h := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, maxAssetBody))
	closeErr := f.Close()
	if copyErr != nil || closeErr != nil {
		os.Remove(tmp)
		return fmt.Errorf("ghrelease: download %s: %w", asset, errors.Join(copyErr, closeErr))
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		os.Remove(tmp)
		return fmt.Errorf("%w: %s (want %s, got %s)", ErrChecksum, asset, want, got)
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/ghrelease/...`
Expected: 全部 PASS。

- [ ] **Step 5: 提交**

```bash
git add internal/ghrelease
git commit -m "feat(ghrelease): download release assets with signature and checksum verification"
```

---

### Task 5: 发布物命名与解包

**Files:**
- Create: `internal/ghrelease/asset.go`
- Test: `internal/ghrelease/asset_test.go`

**Interfaces:**
- Consumes: Task 3 的 `ghtest.TarGz`、`ghtest.Zip`。
- Produces:
  - `func ArchName(goarch string) string`：把 `GOARCH` 映射为发布物里的 `<arch>`，`arm` → `armv7`，其余原样。
  - `func BinaryName(binary, goos string) string`：Windows 加 `.exe`。
  - `func ArchiveName(binary, version, goos, arch string) string`：`<binary>_<version>_<goos>_<arch>.tar.gz`，Windows 为 `.zip`。
  - `func Extract(archive, dstDir string) ([]string, error)`：解包 `.tar.gz` 或 `.zip` 中的普通文件到 `dstDir`，返回解出的相对路径（正斜杠）；拒绝越出 `dstDir` 的条目。

- [ ] **Step 1: 写失败的测试**

`internal/ghrelease/asset_test.go`：

```go
package ghrelease_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/ghrelease/ghtest"
)

func TestNames(t *testing.T) {
	for goarch, want := range map[string]string{"arm": "armv7", "amd64": "amd64", "mipsle": "mipsle", "386": "386"} {
		if got := ghrelease.ArchName(goarch); got != want {
			t.Errorf("ArchName(%q) = %q, want %q", goarch, got, want)
		}
	}
	if got := ghrelease.BinaryName("ovp-agent", "windows"); got != "ovp-agent.exe" {
		t.Errorf("BinaryName windows = %q", got)
	}
	if got := ghrelease.BinaryName("ovp-agent", "linux"); got != "ovp-agent" {
		t.Errorf("BinaryName linux = %q", got)
	}
	if got := ghrelease.ArchiveName("ovp-agent", "0.2.0", "linux", "armv7"); got != "ovp-agent_0.2.0_linux_armv7.tar.gz" {
		t.Errorf("ArchiveName linux = %q", got)
	}
	if got := ghrelease.ArchiveName("ovp-hub", "0.2.0", "windows", "amd64"); got != "ovp-hub_0.2.0_windows_amd64.zip" {
		t.Errorf("ArchiveName windows = %q", got)
	}
}

func TestExtractTarGzAndZip(t *testing.T) {
	files := map[string][]byte{
		"ovp-hub":                           []byte("hub"),
		"agents/ovp-agent_0.2.0_linux_mips": []byte("agent"),
	}
	for name, data := range map[string][]byte{"a.tar.gz": ghtest.TarGz(files), "a.zip": ghtest.Zip(files)} {
		dir := t.TempDir()
		archive := filepath.Join(dir, name)
		os.WriteFile(archive, data, 0o644)
		out := filepath.Join(dir, "out")
		got, err := ghrelease.Extract(archive, out)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		sort.Strings(got)
		if len(got) != 2 || got[0] != "agents/ovp-agent_0.2.0_linux_mips" || got[1] != "ovp-hub" {
			t.Errorf("%s: extracted %v", name, got)
		}
		b, err := os.ReadFile(filepath.Join(out, "agents", "ovp-agent_0.2.0_linux_mips"))
		if err != nil || string(b) != "agent" {
			t.Errorf("%s: nested file = %q, %v", name, b, err)
		}
	}
}

func TestExtractRejectsPathTraversal(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	tw.WriteHeader(&tar.Header{Name: "../evil", Mode: 0o755, Size: 1, Typeflag: tar.TypeReg})
	tw.Write([]byte("x"))
	tw.Close()
	gz.Close()

	dir := t.TempDir()
	archive := filepath.Join(dir, "evil.tar.gz")
	os.WriteFile(archive, buf.Bytes(), 0o644)
	if _, err := ghrelease.Extract(archive, filepath.Join(dir, "out")); err == nil {
		t.Fatal("expected an error for an entry escaping the destination")
	}
	if _, err := os.Stat(filepath.Join(dir, "evil")); !os.IsNotExist(err) {
		t.Fatal("file was written outside the destination directory")
	}
}

func TestExtractUnknownFormat(t *testing.T) {
	if _, err := ghrelease.Extract("thing.rar", t.TempDir()); err == nil {
		t.Fatal("expected an error for an unsupported archive format")
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/ghrelease/ -run "TestNames|TestExtract"`
Expected: 编译失败，`undefined: ghrelease.ArchName` 等。

- [ ] **Step 3: 写实现**

`internal/ghrelease/asset.go`：

```go
package ghrelease

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// ArchName maps a GOARCH value to the <arch> used in release file names.
// Only ARMv7 builds exist, so "arm" always means "armv7".
func ArchName(goarch string) string {
	if goarch == "arm" {
		return "armv7"
	}
	return goarch
}

// BinaryName returns the executable name for goos.
func BinaryName(binary, goos string) string {
	if goos == "windows" {
		return binary + ".exe"
	}
	return binary
}

// ArchiveName returns the release archive name, e.g.
// ovp-agent_0.2.0_linux_armv7.tar.gz or ovp-hub_0.2.0_windows_amd64.zip.
func ArchiveName(binary, version, goos, arch string) string {
	ext := ".tar.gz"
	if goos == "windows" {
		ext = ".zip"
	}
	return binary + "_" + version + "_" + goos + "_" + arch + ext
}

// Extract unpacks the regular files of a .tar.gz or .zip archive into dstDir
// and returns their slash-separated relative paths.
func Extract(archive, dstDir string) ([]string, error) {
	switch {
	case strings.HasSuffix(archive, ".tar.gz"):
		return extractTarGz(archive, dstDir)
	case strings.HasSuffix(archive, ".zip"):
		return extractZip(archive, dstDir)
	}
	return nil, fmt.Errorf("ghrelease: unsupported archive format: %s", filepath.Base(archive))
}

func writeEntry(dstDir, name string, mode fs.FileMode, r io.Reader) error {
	if !filepath.IsLocal(filepath.FromSlash(name)) {
		return fmt.Errorf("ghrelease: archive entry %q escapes the destination", name)
	}
	path := filepath.Join(dstDir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode.Perm()|0o600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(f, io.LimitReader(r, maxAssetBody))
	return errors.Join(copyErr, f.Close())
}

func extractTarGz(archive, dstDir string) ([]string, error) {
	f, err := os.Open(archive)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	var names []string
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return names, nil
		}
		if err != nil {
			return nil, err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		if err := writeEntry(dstDir, hdr.Name, fs.FileMode(hdr.Mode), tr); err != nil {
			return nil, err
		}
		names = append(names, hdr.Name)
	}
}

func extractZip(archive, dstDir string) ([]string, error) {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	var names []string
	for _, zf := range zr.File {
		if !zf.Mode().IsRegular() {
			continue
		}
		rc, err := zf.Open()
		if err != nil {
			return nil, err
		}
		err = writeEntry(dstDir, zf.Name, zf.Mode()|0o755, rc)
		rc.Close()
		if err != nil {
			return nil, err
		}
		names = append(names, zf.Name)
	}
	return names, nil
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/ghrelease/...`
Expected: 全部 PASS。

- [ ] **Step 5: 提交**

```bash
git add internal/ghrelease
git commit -m "feat(ghrelease): add release asset naming and safe archive extraction"
```

---

### Task 6: 安装类型判定

**Files:**
- Create: `internal/installtype/installtype.go`
- Test: `internal/installtype/installtype_test.go`

**Interfaces:**
- Consumes: 无。
- Produces: `const Binary = "binary"`、`Docker = "docker"`、`Package = "package"`；`func FromEnv(v string) string`；`func Detect() string`（读 `OVP_INSTALL_TYPE`）。规则（规格第 13 节）：环境变量值为 `docker` 或 `package`（忽略大小写与首尾空白）时取该值，否则为 `binary`。

- [ ] **Step 1: 写失败的测试**

`internal/installtype/installtype_test.go`：

```go
package installtype

import "testing"

func TestFromEnv(t *testing.T) {
	for in, want := range map[string]string{
		"":         Binary,
		"binary":   Binary,
		"docker":   Docker,
		" Docker ": Docker,
		"package":  Package,
		"PACKAGE":  Package,
		"snap":     Binary, // unknown values fall back to binary
	} {
		if got := FromEnv(in); got != want {
			t.Errorf("FromEnv(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDetectReadsEnvironment(t *testing.T) {
	t.Setenv("OVP_INSTALL_TYPE", "docker")
	if got := Detect(); got != Docker {
		t.Errorf("Detect() = %q, want docker", got)
	}
	t.Setenv("OVP_INSTALL_TYPE", "")
	if got := Detect(); got != Binary {
		t.Errorf("Detect() = %q, want binary", got)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/installtype/`
Expected: 编译失败，`undefined: FromEnv`。

- [ ] **Step 3: 写实现**

`internal/installtype/installtype.go`：

```go
// Package installtype tells how this binary was installed. Managed installs
// (Docker images, OS packages) never replace themselves.
package installtype

import (
	"os"
	"strings"
)

const (
	Binary  = "binary"
	Docker  = "docker"
	Package = "package"
)

// FromEnv interprets the value of OVP_INSTALL_TYPE.
func FromEnv(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case Docker:
		return Docker
	case Package:
		return Package
	}
	return Binary
}

// Detect returns the install type of the running process.
func Detect() string {
	return FromEnv(os.Getenv("OVP_INSTALL_TYPE"))
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/installtype/`
Expected: `ok  github.com/tsix2019/omniviewplus/internal/installtype`。

- [ ] **Step 5: 提交**

```bash
git add internal/installtype
git commit -m "feat(installtype): detect managed installs from OVP_INSTALL_TYPE"
```

如果计划 2（采集端 `Hello.install_type`）或计划 4（`/system/about` 的 `install_type`）各自写了读取 `OVP_INSTALL_TYPE` 的私有逻辑，在这次提交里顺手改为调用 `installtype.Detect()`，保证全项目只有一处判定；若它们没有这类逻辑则跳过。

---

### Task 7: 采集端二进制仓库（`hub/update` 的 `Repo`）

**Files:**
- Create: `hub/update/repo.go`
- Test: `hub/update/repo_test.go`

**Interfaces:**
- Consumes:
  - `semver.Compare(a, b string) int`、`semver.Valid(s string) bool`
  - `ghrelease.Client`、`ghrelease.Release`、`(*ghrelease.Client).Download(ctx, rel, asset, dst string) error`
  - `ghrelease.ArchiveName(binary, version, goos, arch string) string`、`ghrelease.BinaryName(binary, goos string) string`、`ghrelease.Extract(archive, dstDir string) ([]string, error)`
  - 测试用 `ghtest.New`、`(*ghtest.Server).Publish/Replace/Client`、`ghtest.TarGz`
- Produces:

```go
type AgentFile struct {
    Name    string // ovp-agent_<version>_<os>_<arch>[.exe]
    Version string
    OS      string
    Arch    string // release arch name: amd64, arm64, armv7, 386, riscv64, mipsle, mips
    SHA256  string // lowercase hex
    Size    int64
}
func AgentFileName(version, goos, arch string) string
func ParseAgentFileName(name string) (version, goos, arch string, ok bool)
func OpenRepo(root string) (*Repo, error)                       // root = <data_dir>/agents
func (r *Repo) Import(srcDir string) (int, error)               // copy bundled files; a missing srcDir is not an error
func (r *Repo) Get(name string) (AgentFile, bool)
func (r *Repo) Lookup(version, goos, arch string) (AgentFile, bool)
func (r *Repo) Path(f AgentFile) string
func (r *Repo) List(minVersion string) []AgentFile              // version >= minVersion, ascending by version then name
func (r *Repo) Newest(goos, arch, minVersion string) (AgentFile, bool)
func (r *Repo) Sums(minVersion string) []byte                   // "<hex>  <name>\n" per List entry
func (r *Repo) Fetch(ctx context.Context, gh *ghrelease.Client, rel *ghrelease.Release, goos, arch string) (AgentFile, error)
```

磁盘布局：`<root>/<version>/ovp-agent_<version>_<os>_<arch>[.exe]`，存放**未压缩**的可执行文件。以 `.` 开头的目录是下载用的临时目录，扫描时忽略。文件名是白名单的唯一依据：只有 `ParseAgentFileName` 认可的名字才会进入索引。

- [ ] **Step 1: 写失败的测试**

`hub/update/repo_test.go`：

```go
package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/ghrelease/ghtest"
)

const testRepo = "tsix2019/omniviewplus"

// bundle writes files into a fresh directory, like the agents/ dir of a release.
func bundle(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func openRepo(t *testing.T, files map[string]string) *Repo {
	t.Helper()
	r, err := OpenRepo(filepath.Join(t.TempDir(), "agents"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Import(bundle(t, files)); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestAgentFileNames(t *testing.T) {
	if got := AgentFileName("0.2.0", "linux", "armv7"); got != "ovp-agent_0.2.0_linux_armv7" {
		t.Errorf("linux name = %q", got)
	}
	if got := AgentFileName("0.2.0", "windows", "amd64"); got != "ovp-agent_0.2.0_windows_amd64.exe" {
		t.Errorf("windows name = %q", got)
	}
	v, goos, arch, ok := ParseAgentFileName("ovp-agent_0.2.0_linux_mipsle")
	if !ok || v != "0.2.0" || goos != "linux" || arch != "mipsle" {
		t.Errorf("parse = %q %q %q %v", v, goos, arch, ok)
	}
	for _, bad := range []string{
		"SHA256SUMS",
		"ovp-agent",
		"ovp-agent_0.2.0_linux_amd64.exe", // .exe only on windows
		"ovp-agent_0.2.0_windows_amd64",   // windows needs .exe
		"ovp-agent_0.2.0_plan9_amd64",
		"ovp-agent_0.2.0_linux_sparc",
		"ovp-agent_notaversion_linux_amd64",
		"../ovp-agent_0.2.0_linux_amd64",
		"ovp-agent_0.2.0_linux_amd64/../../etc/passwd",
		"ovp-hub_0.2.0_linux_amd64",
	} {
		if _, _, _, ok := ParseAgentFileName(bad); ok {
			t.Errorf("ParseAgentFileName(%q) accepted a bad name", bad)
		}
	}
}

func TestImportCopiesHashesAndPersists(t *testing.T) {
	root := filepath.Join(t.TempDir(), "agents")
	r, err := OpenRepo(root)
	if err != nil {
		t.Fatal(err)
	}
	src := bundle(t, map[string]string{
		"ovp-agent_0.2.0_linux_amd64":       "linux-amd64-binary",
		"ovp-agent_0.2.0_windows_amd64.exe": "windows-binary",
		"README.txt":                        "ignored",
	})
	n, err := r.Import(src)
	if err != nil || n != 2 {
		t.Fatalf("Import = %d, %v; want 2 files", n, err)
	}
	if n, _ := r.Import(src); n != 0 {
		t.Errorf("second Import copied %d files, want 0", n)
	}

	f, ok := r.Lookup("0.2.0", "linux", "amd64")
	if !ok {
		t.Fatal("linux/amd64 not found after import")
	}
	sum := sha256.Sum256([]byte("linux-amd64-binary"))
	if f.SHA256 != hex.EncodeToString(sum[:]) || f.Size != int64(len("linux-amd64-binary")) {
		t.Errorf("file = %+v", f)
	}
	if want := filepath.Join(root, "0.2.0", "ovp-agent_0.2.0_linux_amd64"); r.Path(f) != want {
		t.Errorf("Path = %q, want %q", r.Path(f), want)
	}
	if b, _ := os.ReadFile(r.Path(f)); string(b) != "linux-amd64-binary" {
		t.Errorf("stored content = %q", b)
	}

	reopened, err := OpenRepo(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := reopened.Get("ovp-agent_0.2.0_windows_amd64.exe"); !ok {
		t.Error("files must survive reopening the repository")
	}
}

func TestImportMissingDirIsNotAnError(t *testing.T) {
	r, _ := OpenRepo(filepath.Join(t.TempDir(), "agents"))
	if n, err := r.Import(filepath.Join(t.TempDir(), "does-not-exist")); n != 0 || err != nil {
		t.Fatalf("Import = %d, %v", n, err)
	}
}

func TestListNewestAndSumsRespectMinVersion(t *testing.T) {
	r := openRepo(t, map[string]string{
		"ovp-agent_0.1.0_linux_amd64":  "old",
		"ovp-agent_0.9.0_linux_amd64":  "nine",
		"ovp-agent_0.10.0_linux_amd64": "ten",
		"ovp-agent_0.10.0_linux_arm64": "ten-arm64",
	})
	var names []string
	for _, f := range r.List("0.9.0") {
		names = append(names, f.Name)
	}
	want := "ovp-agent_0.9.0_linux_amd64,ovp-agent_0.10.0_linux_amd64,ovp-agent_0.10.0_linux_arm64"
	if strings.Join(names, ",") != want {
		t.Errorf("List = %v", names)
	}

	newest, ok := r.Newest("linux", "amd64", "0.9.0")
	if !ok || newest.Version != "0.10.0" {
		t.Errorf("Newest = %+v, %v", newest, ok)
	}
	if _, ok := r.Newest("linux", "riscv64", "0.0.0"); ok {
		t.Error("Newest must report false when no file matches")
	}

	sums := string(r.Sums("0.10.0"))
	ten := sha256.Sum256([]byte("ten"))
	if !strings.Contains(sums, hex.EncodeToString(ten[:])+"  ovp-agent_0.10.0_linux_amd64\n") {
		t.Errorf("Sums missing the 0.10.0 amd64 line:\n%s", sums)
	}
	if strings.Contains(sums, "0.9.0") || strings.Contains(sums, "0.1.0") {
		t.Errorf("Sums lists versions below the minimum:\n%s", sums)
	}
}

func TestFetchDownloadsVerifiesAndExtracts(t *testing.T) {
	gh := ghtest.New(t, testRepo)
	gh.Publish("0.3.0", map[string][]byte{
		"ovp-agent_0.3.0_linux_armv7.tar.gz": ghtest.TarGz(map[string][]byte{"ovp-agent": []byte("armv7-binary"), "LICENSE": []byte("x")}),
		"ovp-agent_0.3.0_windows_amd64.zip":  ghtest.Zip(map[string][]byte{"ovp-agent.exe": []byte("win-binary")}),
	})
	c := &ghrelease.Client{Repo: testRepo, HTTP: gh.Client()}
	rel, err := c.Latest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	r, _ := OpenRepo(filepath.Join(t.TempDir(), "agents"))

	f, err := r.Fetch(context.Background(), c, rel, "linux", "armv7")
	if err != nil {
		t.Fatal(err)
	}
	if f.Name != "ovp-agent_0.3.0_linux_armv7" {
		t.Errorf("Name = %q", f.Name)
	}
	if b, _ := os.ReadFile(r.Path(f)); string(b) != "armv7-binary" {
		t.Errorf("content = %q", b)
	}
	w, err := r.Fetch(context.Background(), c, rel, "windows", "amd64")
	if err != nil || w.Name != "ovp-agent_0.3.0_windows_amd64.exe" {
		t.Fatalf("windows fetch = %+v, %v", w, err)
	}

	before := len(gh.Requests())
	if _, err := r.Fetch(context.Background(), c, rel, "linux", "armv7"); err != nil {
		t.Fatal(err)
	}
	if len(gh.Requests()) != before {
		t.Error("Fetch must not download a file the repository already has")
	}
}

func TestFetchRejectsTamperedRelease(t *testing.T) {
	gh := ghtest.New(t, testRepo)
	gh.Publish("0.3.0", map[string][]byte{
		"ovp-agent_0.3.0_linux_amd64.tar.gz": ghtest.TarGz(map[string][]byte{"ovp-agent": []byte("good")}),
	})
	c := &ghrelease.Client{Repo: testRepo, HTTP: gh.Client()}
	rel, _ := c.Latest(context.Background())
	gh.Replace("ovp-agent_0.3.0_linux_amd64.tar.gz", ghtest.TarGz(map[string][]byte{"ovp-agent": []byte("evil")}))

	root := filepath.Join(t.TempDir(), "agents")
	r, _ := OpenRepo(root)
	if _, err := r.Fetch(context.Background(), c, rel, "linux", "amd64"); err == nil {
		t.Fatal("expected an error for a tampered archive")
	}
	if _, ok := r.Lookup("0.3.0", "linux", "amd64"); ok {
		t.Fatal("a tampered file must never enter the repository")
	}
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		t.Errorf("leftover entry in repository root: %s", e.Name())
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./hub/update/`
Expected: 编译失败，`undefined: OpenRepo`、`undefined: AgentFileName` 等。

- [ ] **Step 3: 写实现**

`hub/update/repo.go`：

```go
// Package update checks GitHub for new releases, keeps the repository of
// agent binaries that the hub serves under /dl/, and pushes agent upgrades.
package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/semver"
)

// AgentFile is one uncompressed agent executable held by the repository.
type AgentFile struct {
	Name    string // ovp-agent_<version>_<os>_<arch>[.exe]
	Version string
	OS      string
	Arch    string // release arch name: amd64, arm64, armv7, 386, riscv64, mipsle, mips
	SHA256  string // lowercase hex
	Size    int64
}

var agentFileRe = regexp.MustCompile(`^ovp-agent_([0-9A-Za-z.+-]+)_(linux|windows|darwin)_(amd64|arm64|armv7|386|riscv64|mipsle|mips)(\.exe)?$`)

// AgentFileName returns the /dl/ file name of an agent binary.
func AgentFileName(version, goos, arch string) string {
	return ghrelease.BinaryName("ovp-agent_"+version+"_"+goos+"_"+arch, goos)
}

// ParseAgentFileName is the whitelist for agent file names: anything it
// rejects is never stored or served.
func ParseAgentFileName(name string) (version, goos, arch string, ok bool) {
	m := agentFileRe.FindStringSubmatch(name)
	if m == nil || !semver.Valid(m[1]) || (m[2] == "windows") != (m[4] == ".exe") {
		return "", "", "", false
	}
	return m[1], m[2], m[3], true
}

// Repo stores agent binaries under <root>/<version>/<name>.
type Repo struct {
	root string

	mu    sync.RWMutex
	files map[string]AgentFile
}

// OpenRepo opens (creating if needed) the repository at root and indexes it.
func OpenRepo(root string) (*Repo, error) {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	r := &Repo{root: root, files: map[string]AgentFile{}}
	versions, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	for _, v := range versions {
		if !v.IsDir() || strings.HasPrefix(v.Name(), ".") {
			continue
		}
		entries, err := os.ReadDir(filepath.Join(root, v.Name()))
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			version, goos, arch, ok := ParseAgentFileName(e.Name())
			if !ok || version != v.Name() || !e.Type().IsRegular() {
				continue
			}
			sum, size, err := hashFile(filepath.Join(root, v.Name(), e.Name()))
			if err != nil {
				return nil, err
			}
			r.files[e.Name()] = AgentFile{Name: e.Name(), Version: version, OS: goos, Arch: arch, SHA256: sum, Size: size}
		}
	}
	return r, nil
}

func hashFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// add copies srcPath into the repository under the given (whitelisted) name.
func (r *Repo) add(srcPath, name string) (AgentFile, error) {
	version, goos, arch, ok := ParseAgentFileName(name)
	if !ok {
		return AgentFile{}, fmt.Errorf("update: %q is not an agent file name", name)
	}
	src, err := os.Open(srcPath)
	if err != nil {
		return AgentFile{}, err
	}
	defer src.Close()
	dir := filepath.Join(r.root, version)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return AgentFile{}, err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return AgentFile{}, err
	}
	h := sha256.New()
	size, copyErr := io.Copy(io.MultiWriter(tmp, h), src)
	closeErr := tmp.Close()
	if err := errors.Join(copyErr, closeErr, os.Chmod(tmp.Name(), 0o755)); err != nil {
		os.Remove(tmp.Name())
		return AgentFile{}, err
	}
	if err := os.Rename(tmp.Name(), filepath.Join(dir, name)); err != nil {
		os.Remove(tmp.Name())
		return AgentFile{}, err
	}
	f := AgentFile{Name: name, Version: version, OS: goos, Arch: arch, SHA256: hex.EncodeToString(h.Sum(nil)), Size: size}
	r.mu.Lock()
	r.files[name] = f
	r.mu.Unlock()
	return f, nil
}

// Import copies every agent binary found directly in srcDir (the agents/
// directory shipped next to ovp-hub) that the repository does not have yet.
// It returns how many files were copied.
func (r *Repo) Import(srcDir string) (int, error) {
	entries, err := os.ReadDir(srcDir)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	n := 0
	for _, e := range entries {
		if _, _, _, ok := ParseAgentFileName(e.Name()); !ok || !e.Type().IsRegular() {
			continue
		}
		if _, have := r.Get(e.Name()); have {
			continue
		}
		if _, err := r.add(filepath.Join(srcDir, e.Name()), e.Name()); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

func (r *Repo) Get(name string) (AgentFile, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	f, ok := r.files[name]
	return f, ok
}

func (r *Repo) Lookup(version, goos, arch string) (AgentFile, bool) {
	return r.Get(AgentFileName(version, goos, arch))
}

// Path returns where f is stored. f must come from this repository.
func (r *Repo) Path(f AgentFile) string {
	return filepath.Join(r.root, f.Version, f.Name)
}

// List returns the files whose version is at least minVersion, ordered by
// ascending version and then name.
func (r *Repo) List(minVersion string) []AgentFile {
	r.mu.RLock()
	out := make([]AgentFile, 0, len(r.files))
	for _, f := range r.files {
		if semver.Compare(f.Version, minVersion) >= 0 {
			out = append(out, f)
		}
	}
	r.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		if c := semver.Compare(out[i].Version, out[j].Version); c != 0 {
			return c < 0
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// Newest returns the highest-version file for goos/arch that is at least minVersion.
func (r *Repo) Newest(goos, arch, minVersion string) (AgentFile, bool) {
	var best AgentFile
	found := false
	for _, f := range r.List(minVersion) {
		if f.OS == goos && f.Arch == arch {
			best, found = f, true // List is ascending, so the last match wins
		}
	}
	return best, found
}

// Sums renders a sha256sum-compatible listing of List(minVersion).
func (r *Repo) Sums(minVersion string) []byte {
	var buf bytes.Buffer
	for _, f := range r.List(minVersion) {
		fmt.Fprintf(&buf, "%s  %s\n", f.SHA256, f.Name)
	}
	return buf.Bytes()
}

// Fetch downloads the agent archive for goos/arch from rel, verifies it, and
// stores the extracted executable. It is a no-op when the file is present.
func (r *Repo) Fetch(ctx context.Context, gh *ghrelease.Client, rel *ghrelease.Release, goos, arch string) (AgentFile, error) {
	if f, ok := r.Lookup(rel.Version, goos, arch); ok {
		return f, nil
	}
	tmp, err := os.MkdirTemp(r.root, ".fetch-*")
	if err != nil {
		return AgentFile{}, err
	}
	defer os.RemoveAll(tmp)
	asset := ghrelease.ArchiveName("ovp-agent", rel.Version, goos, arch)
	archive := filepath.Join(tmp, asset)
	if err := gh.Download(ctx, rel, asset, archive); err != nil {
		return AgentFile{}, err
	}
	if _, err := ghrelease.Extract(archive, filepath.Join(tmp, "x")); err != nil {
		return AgentFile{}, err
	}
	return r.add(filepath.Join(tmp, "x", ghrelease.BinaryName("ovp-agent", goos)), AgentFileName(rel.Version, goos, arch))
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./hub/update/`
Expected: `ok  github.com/tsix2019/omniviewplus/hub/update`。

- [ ] **Step 5: 提交**

```bash
git add hub/update
git commit -m "feat(hub/update): add the agent binary repository"
```

---

### Task 8: 周期检查器与更新状态

**Files:**
- Create: `hub/update/service.go`
- Test: `hub/update/service_test.go`

**Interfaces:**
- Consumes:
  - `clock.Clock`（`After`、`NewTicker`、`Now`）、`clock.NewFake(start time.Time) *Fake`、`(*Fake).Advance(d time.Duration)`、`clock.Ticker`
  - `(*ghrelease.Client).Latest(ctx) (*ghrelease.Release, error)`、`semver.Compare`、`semver.Valid`
  - `store.Device`（字段 `ID`、`OS`、`Arch`、`AgentVersion`、`InstallType`）
  - `ovpv1.Upgrade`、`ovpv1.UpgradeResult`（`github.com/tsix2019/omniviewplus/proto/ovp/v1`）
  - Task 7 的 `*Repo`
- Produces:

```go
const (
    KeyLatest    = "update.latest"      // version without "v"
    KeyCheckedAt = "update.checked_at"  // decimal Unix milliseconds
    KeyNotesURL  = "update.notes_url"
    FirstCheckDelay = 5 * time.Minute
    CheckInterval   = 24 * time.Hour
)
var ErrDisabled = errors.New("update: checks are disabled")

// Implemented by *store.Store.
type Settings interface {
    GetSetting(ctx context.Context, key string) (string, bool, error)
    SetSetting(ctx context.Context, key, value string) error
}
// Implemented by *store.Store.
type Devices interface {
    GetDevice(ctx context.Context, id int64) (*store.Device, error)
}
// Implemented by *ingest.Hub.
type Agents interface {
    Online(deviceID int64) bool
    SendUpgrade(deviceID int64, u *ovpv1.Upgrade) bool
    OnUpgradeResult(fn func(deviceID int64, r *ovpv1.UpgradeResult))
}

type Options struct {
    Settings  Settings
    Devices   Devices
    Agents    Agents
    Clock     clock.Clock
    GitHub    *ghrelease.Client
    Repo      *Repo
    Enabled   bool         // config key update.check / OVP_UPDATE_CHECK
    Version   string       // meta.Version
    PublicURL string       // config key public_url; may be empty
    Logger    *slog.Logger // nil = slog.Default()
}

type Status struct {
    Enabled   bool   `json:"enabled"`
    CheckedAt int64  `json:"checked_at"` // Unix ms; 0 = never checked
    Latest    string `json:"latest"`     // "" = unknown
    Available bool   `json:"available"`
    NotesURL  string `json:"notes_url"`
}

func New(o Options) *Service
func (s *Service) Run(ctx context.Context)                        // blocks; returns at once when disabled
func (s *Service) CheckNow(ctx context.Context) (Status, error)   // ErrDisabled when disabled
func (s *Service) Status(ctx context.Context) (Status, error)
```

行为：`Run` 在启动 `FirstCheckDelay` 后做第一次检查，之后每 `CheckInterval` 一次；`Enabled=false` 时 `Run` 立即返回且永不联网。检查失败只记日志，不改 `settings`。`Available` 为真当且仅当当前版本是合法语义化版本且 `Latest` 比它新（开发版 `dev` 永远为假）。

- [ ] **Step 1: 写失败的测试**

`hub/update/service_test.go`：

```go
package update

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/ghrelease/ghtest"
)

type memSettings struct {
	mu sync.Mutex
	m  map[string]string
}

func newMemSettings() *memSettings { return &memSettings{m: map[string]string{}} }

func (s *memSettings) GetSetting(_ context.Context, key string) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.m[key]
	return v, ok, nil
}

func (s *memSettings) SetSetting(_ context.Context, key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[key] = value
	return nil
}

// signalClock reports every timer or ticker the code under test arms, so a
// test can advance the fake clock only once the goroutine is really waiting.
type signalClock struct {
	clock.Clock
	armed chan struct{}
}

func (c signalClock) After(d time.Duration) <-chan time.Time {
	ch := c.Clock.After(d)
	c.armed <- struct{}{}
	return ch
}

func (c signalClock) NewTicker(d time.Duration) clock.Ticker {
	t := c.Clock.NewTicker(d)
	c.armed <- struct{}{}
	return t
}

// await fails the test instead of hanging if the signal never arrives.
func await(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}

var t0 = time.Date(2027, 1, 15, 12, 0, 0, 0, time.UTC)

func newService(t *testing.T, version string, enabled bool) (*Service, *ghtest.Server, *memSettings, *clock.Fake) {
	t.Helper()
	gh := ghtest.New(t, testRepo)
	fake := clock.NewFake(t0)
	settings := newMemSettings()
	repo, err := OpenRepo(filepath.Join(t.TempDir(), "agents"))
	if err != nil {
		t.Fatal(err)
	}
	s := New(Options{
		Settings: settings,
		Clock:    fake,
		GitHub:   &ghrelease.Client{Repo: testRepo, HTTP: gh.Client()},
		Repo:     repo,
		Enabled:  enabled,
		Version:  version,
	})
	return s, gh, settings, fake
}

func TestCheckNowStoresResult(t *testing.T) {
	s, gh, settings, _ := newService(t, "0.1.0", true)
	gh.Publish("0.2.0", nil)

	st, err := s.CheckNow(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := Status{
		Enabled: true, CheckedAt: t0.UnixMilli(), Latest: "0.2.0", Available: true,
		NotesURL: "https://github.com/tsix2019/omniviewplus/releases/tag/v0.2.0",
	}
	if st != want {
		t.Errorf("status = %+v\nwant     %+v", st, want)
	}
	for key, wantVal := range map[string]string{
		KeyLatest:    "0.2.0",
		KeyCheckedAt: "1800014400000",
		KeyNotesURL:  "https://github.com/tsix2019/omniviewplus/releases/tag/v0.2.0",
	} {
		if got := settings.m[key]; got != wantVal {
			t.Errorf("settings[%s] = %q, want %q", key, got, wantVal)
		}
	}
	if again, err := s.Status(context.Background()); err != nil || again != want {
		t.Errorf("Status() = %+v, %v", again, err)
	}
}

func TestStatusBeforeAnyCheck(t *testing.T) {
	s, _, _, _ := newService(t, "0.1.0", true)
	st, err := s.Status(context.Background())
	if err != nil || st != (Status{Enabled: true}) {
		t.Fatalf("Status = %+v, %v", st, err)
	}
}

func TestAvailableOnlyForNewerReleases(t *testing.T) {
	for current, want := range map[string]bool{"0.1.0": true, "0.2.0": false, "0.3.0": false, "dev": false} {
		s, gh, _, _ := newService(t, current, true)
		gh.Publish("0.2.0", nil)
		st, err := s.CheckNow(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if st.Available != want {
			t.Errorf("current %s: Available = %v, want %v", current, st.Available, want)
		}
	}
}

func TestFailedCheckKeepsPreviousResult(t *testing.T) {
	s, gh, settings, fake := newService(t, "0.1.0", true)
	gh.Publish("0.2.0", nil)
	if _, err := s.CheckNow(context.Background()); err != nil {
		t.Fatal(err)
	}
	fake.Advance(time.Hour)
	gh.SetAPIStatus(http.StatusInternalServerError)
	if _, err := s.CheckNow(context.Background()); err == nil {
		t.Fatal("expected an error when GitHub is unreachable")
	}
	if settings.m[KeyLatest] != "0.2.0" || settings.m[KeyCheckedAt] != "1800014400000" {
		t.Errorf("a failed check must not change stored results: %v", settings.m)
	}
}

// Privacy: with update checks off, nothing is ever sent.
func TestDisabledNeverContactsGitHub(t *testing.T) {
	s, gh, _, _ := newService(t, "0.1.0", false)
	gh.Publish("0.2.0", nil)

	done := make(chan struct{})
	go func() { s.Run(context.Background()); close(done) }()
	await(t, done, "Run to return immediately when disabled")

	if _, err := s.CheckNow(context.Background()); !errors.Is(err, ErrDisabled) {
		t.Errorf("CheckNow = %v, want ErrDisabled", err)
	}
	if st, _ := s.Status(context.Background()); st.Enabled {
		t.Error("Status.Enabled must be false")
	}
	if n := len(gh.Requests()); n != 0 {
		t.Errorf("%d requests were sent although checks are disabled", n)
	}
}

func TestRunChecksAfterFiveMinutesThenDaily(t *testing.T) {
	gh := ghtest.New(t, testRepo)
	gh.Publish("0.2.0", nil)
	fake := clock.NewFake(t0)
	clk := signalClock{Clock: fake, armed: make(chan struct{}, 4)}
	checked := make(chan struct{}, 4)
	settings := newMemSettings()
	repo, _ := OpenRepo(filepath.Join(t.TempDir(), "agents"))
	s := New(Options{
		Settings: settings, Clock: clk, Repo: repo, Enabled: true, Version: "0.1.0",
		GitHub: &ghrelease.Client{Repo: testRepo, HTTP: gh.Client()},
	})
	s.afterCheck = func() { checked <- struct{}{} }

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()

	await(t, clk.armed, "the first-check timer")
	fake.Advance(FirstCheckDelay - time.Second)
	if n := len(gh.Requests()); n != 0 {
		t.Fatalf("checked %d times before the 5 minute delay elapsed", n)
	}
	fake.Advance(time.Second)
	await(t, checked, "the first check")
	if settings.m[KeyLatest] != "0.2.0" {
		t.Fatalf("first check did not store the result: %v", settings.m)
	}

	await(t, clk.armed, "the daily ticker")
	gh.Publish("0.3.0", nil)
	fake.Advance(CheckInterval)
	await(t, checked, "the second check")
	if settings.m[KeyLatest] != "0.3.0" {
		t.Fatalf("daily check did not store the result: %v", settings.m)
	}

	cancel()
	await(t, done, "Run to stop after cancel")
}
```

说明：`t0` 是 2027-01-15 12:00:00 UTC，对应 Unix 毫秒 `1800014400000`。测试里的 `time.After(10 * time.Second)` 只是防止挂死的看门狗，不是等待手段；所有推进都靠假时钟和信号通道。

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./hub/update/ -run "TestCheckNow|TestStatus|TestAvailable|TestFailed|TestDisabled|TestRun"`
Expected: 编译失败，`undefined: New`、`undefined: Options`、`undefined: Status` 等。

- [ ] **Step 3: 写实现**

`hub/update/service.go`：

```go
package update

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/semver"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

const (
	KeyLatest    = "update.latest"     // version without "v"
	KeyCheckedAt = "update.checked_at" // decimal Unix milliseconds
	KeyNotesURL  = "update.notes_url"

	FirstCheckDelay = 5 * time.Minute
	CheckInterval   = 24 * time.Hour
)

var ErrDisabled = errors.New("update: checks are disabled")

// Settings is implemented by *store.Store.
type Settings interface {
	GetSetting(ctx context.Context, key string) (string, bool, error)
	SetSetting(ctx context.Context, key, value string) error
}

// Devices is implemented by *store.Store.
type Devices interface {
	GetDevice(ctx context.Context, id int64) (*store.Device, error)
}

// Agents is implemented by *ingest.Hub.
type Agents interface {
	Online(deviceID int64) bool
	SendUpgrade(deviceID int64, u *ovpv1.Upgrade) bool
	OnUpgradeResult(fn func(deviceID int64, r *ovpv1.UpgradeResult))
}

type Options struct {
	Settings  Settings
	Devices   Devices
	Agents    Agents
	Clock     clock.Clock
	GitHub    *ghrelease.Client
	Repo      *Repo
	Enabled   bool         // config key update.check / OVP_UPDATE_CHECK
	Version   string       // meta.Version
	PublicURL string       // config key public_url; may be empty
	Logger    *slog.Logger // nil = slog.Default()
}

// Status is the "update" object of GET /api/v1/system/about and the response
// of POST /api/v1/system/update-check.
type Status struct {
	Enabled   bool   `json:"enabled"`
	CheckedAt int64  `json:"checked_at"` // Unix ms; 0 = never checked
	Latest    string `json:"latest"`     // "" = unknown
	Available bool   `json:"available"`
	NotesURL  string `json:"notes_url"`
}

type Service struct {
	settings  Settings
	devices   Devices
	agents    Agents
	clk       clock.Clock
	gh        *ghrelease.Client
	repo      *Repo
	enabled   bool
	version   string
	publicURL string
	log       *slog.Logger

	afterCheck func() // test hook: called after every periodic check
}

func New(o Options) *Service {
	log := o.Logger
	if log == nil {
		log = slog.Default()
	}
	s := &Service{
		settings: o.Settings, devices: o.Devices, agents: o.Agents, clk: o.Clock,
		gh: o.GitHub, repo: o.Repo, enabled: o.Enabled, version: o.Version,
		publicURL: o.PublicURL, log: log,
	}
	if o.Agents != nil {
		o.Agents.OnUpgradeResult(func(deviceID int64, r *ovpv1.UpgradeResult) {
			if r.GetOk() {
				s.log.Info("agent upgraded", "device_id", deviceID, "version", r.GetVersion())
				return
			}
			s.log.Warn("agent upgrade failed", "device_id", deviceID, "version", r.GetVersion(), "error", r.GetError())
		})
	}
	return s
}

// Run performs the first check FirstCheckDelay after start and then one
// every CheckInterval until ctx is done. It returns at once when disabled.
func (s *Service) Run(ctx context.Context) {
	if !s.enabled {
		return
	}
	select {
	case <-ctx.Done():
		return
	case <-s.clk.After(FirstCheckDelay):
	}
	s.periodic(ctx)
	t := s.clk.NewTicker(CheckInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C():
			s.periodic(ctx)
		}
	}
}

func (s *Service) periodic(ctx context.Context) {
	if _, err := s.CheckNow(ctx); err != nil {
		s.log.Warn("update check failed", "error", err)
	}
	if s.afterCheck != nil {
		s.afterCheck()
	}
}

// CheckNow asks GitHub for the latest release and stores the answer. A
// failed check leaves the stored result untouched.
func (s *Service) CheckNow(ctx context.Context) (Status, error) {
	if !s.enabled {
		return Status{}, ErrDisabled
	}
	rel, err := s.gh.Latest(ctx)
	if err != nil {
		return Status{}, err
	}
	now := s.clk.Now().UnixMilli()
	for _, kv := range [][2]string{
		{KeyLatest, rel.Version},
		{KeyNotesURL, rel.NotesURL},
		{KeyCheckedAt, strconv.FormatInt(now, 10)},
	} {
		if err := s.settings.SetSetting(ctx, kv[0], kv[1]); err != nil {
			return Status{}, err
		}
	}
	return s.Status(ctx)
}

// Status reports the stored result of the last successful check.
func (s *Service) Status(ctx context.Context) (Status, error) {
	st := Status{Enabled: s.enabled}
	latest, _, err := s.settings.GetSetting(ctx, KeyLatest)
	if err != nil {
		return st, err
	}
	notes, _, err := s.settings.GetSetting(ctx, KeyNotesURL)
	if err != nil {
		return st, err
	}
	checked, _, err := s.settings.GetSetting(ctx, KeyCheckedAt)
	if err != nil {
		return st, err
	}
	st.Latest, st.NotesURL = latest, notes
	st.CheckedAt, _ = strconv.ParseInt(checked, 10, 64)
	st.Available = latest != "" && semver.Valid(s.version) && semver.Compare(latest, s.version) > 0
	return st, nil
}

// minVersion is the oldest agent version the hub serves: its own version, or
// everything for development builds.
func (s *Service) minVersion() string {
	if semver.Valid(s.version) {
		return s.version
	}
	return "0.0.0"
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./hub/update/`
Expected: 全部 PASS。

如果 `TestRunChecksAfterFiveMinutesThenDaily` 在 `await(... "the first check")` 超时：说明 `clock.Fake` 的 `After`/`NewTicker` 通道不是在 `Advance` 中同步触发的。先读 `internal/clock` 的实现确认语义，再调整本测试的推进方式，不要在产品代码里加 `sleep`。

- [ ] **Step 5: 提交**

```bash
git add hub/update
git commit -m "feat(hub/update): check GitHub for new releases on a schedule"
```

---

### Task 9: 推送采集端升级的业务逻辑

**Files:**
- Create: `hub/update/upgrade.go`
- Test: `hub/update/upgrade_test.go`

**Interfaces:**
- Consumes:
  - Task 8 的 `Service`（字段 `devices Devices`、`agents Agents`、`repo *Repo`、`gh *ghrelease.Client`、`enabled bool`、`publicURL string`、`settings Settings`）、`(*Service).minVersion() string`、`KeyLatest`
  - Task 7 的 `(*Repo).Lookup`、`Newest`、`Fetch`、`AgentFile`
  - `store.ErrNotFound`、`store.Device`
  - `installtype.Binary`、`ghrelease.ArchName(goarch string) string`
  - `ovpv1.Upgrade{Version, Url, Sha256 string; Size uint64}`
- Produces:

```go
// OpError is a failure with an HTTP status and a stable machine-readable code.
type OpError struct { Status int; Code, Message string }
func (e *OpError) Error() string

type UpgradeOutcome struct {
    DeviceID    int64  `json:"device_id"`
    FromVersion string `json:"from_version"`
    Version     string `json:"version"`
}

// version "" means the newest version the hub can provide.
func (s *Service) Upgrade(ctx context.Context, deviceID int64, version string) (UpgradeOutcome, error)
```

错误码表（`Upgrade` 返回的 `*OpError`，路由原样映射为 HTTP 响应）：

| 状态 | code | 条件 |
|---|---|---|
| 404 | `not_found` | 设备不存在 |
| 409 | `managed_install` | 设备 `install_type` 不是 `binary` |
| 409 | `device_offline` | 设备不在线，或发送时连接已断开 |
| 400 | `invalid_version` | 版本号不合法，或低于服务端自身版本（`/dl/` 不提供更旧的版本） |
| 409 | `already_up_to_date` | 目标版本不高于设备当前版本，或没有可提供的更新版本 |
| 404 | `agent_unavailable` | 仓库里没有该版本该平台的文件，且无法从 GitHub 取得（检查更新已关闭，或 GitHub 最新版本不是所请求的版本） |
| 502 | `download_failed` | 访问 GitHub、下载或校验失败 |

`Upgrade.url`：`public_url` 非空时为 `<public_url>/dl/<文件名>`，否则为以 `/` 开头的相对路径 `/dl/<文件名>`（采集端按自己的 `OVP_HUB` 解析，见文末「规格澄清」）。

- [ ] **Step 1: 写失败的测试**

`hub/update/upgrade_test.go`：

```go
package update

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/ghrelease/ghtest"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

type fakeDevices struct{ dev *store.Device }

func (f fakeDevices) GetDevice(_ context.Context, id int64) (*store.Device, error) {
	if f.dev == nil || f.dev.ID != id {
		return nil, store.ErrNotFound
	}
	return f.dev, nil
}

type fakeAgents struct {
	online bool
	refuse bool // SendUpgrade reports false, as if the connection just dropped
	sent   []*ovpv1.Upgrade
}

func (f *fakeAgents) Online(int64) bool { return f.online }
func (f *fakeAgents) SendUpgrade(_ int64, u *ovpv1.Upgrade) bool {
	if f.refuse {
		return false
	}
	f.sent = append(f.sent, u)
	return true
}
func (f *fakeAgents) OnUpgradeResult(func(int64, *ovpv1.UpgradeResult)) {}

type upgradeEnv struct {
	svc      *Service
	gh       *ghtest.Server
	agents   *fakeAgents
	dev      *store.Device
	settings *memSettings
}

// newUpgradeEnv builds a hub at version 0.1.0 whose repository holds agent
// 0.1.0 and 0.2.0 for linux/amd64 and 0.2.0 for linux/armv7, with one online
// linux/amd64 device running agent 0.1.0.
func newUpgradeEnv(t *testing.T, enabled bool, publicURL string) *upgradeEnv {
	t.Helper()
	gh := ghtest.New(t, testRepo)
	repo := openRepo(t, map[string]string{
		"ovp-agent_0.1.0_linux_amd64": "agent-0.1.0",
		"ovp-agent_0.2.0_linux_amd64": "agent-0.2.0",
		"ovp-agent_0.2.0_linux_armv7": "agent-0.2.0-armv7",
	})
	e := &upgradeEnv{
		gh:       gh,
		agents:   &fakeAgents{online: true},
		dev:      &store.Device{ID: 7, Name: "web-1", OS: "linux", Arch: "amd64", AgentVersion: "0.1.0", InstallType: "binary"},
		settings: newMemSettings(),
	}
	e.svc = New(Options{
		Settings: e.settings, Devices: fakeDevices{dev: e.dev}, Agents: e.agents,
		Clock: clock.NewFake(t0), Repo: repo, Enabled: enabled, Version: "0.1.0", PublicURL: publicURL,
		GitHub: &ghrelease.Client{Repo: testRepo, HTTP: gh.Client()},
	})
	return e
}

func wantOpError(t *testing.T, err error, status int, code string) {
	t.Helper()
	var op *OpError
	if !errors.As(err, &op) {
		t.Fatalf("got %v (%T), want *OpError %d %s", err, err, status, code)
	}
	if op.Status != status || op.Code != code {
		t.Fatalf("got %d %s (%s), want %d %s", op.Status, op.Code, op.Message, status, code)
	}
}

func TestUpgradeSendsBundledVersion(t *testing.T) {
	e := newUpgradeEnv(t, true, "https://mon.example.com/")
	out, err := e.svc.Upgrade(context.Background(), 7, "0.2.0")
	if err != nil {
		t.Fatal(err)
	}
	if out != (UpgradeOutcome{DeviceID: 7, FromVersion: "0.1.0", Version: "0.2.0"}) {
		t.Errorf("outcome = %+v", out)
	}
	if len(e.agents.sent) != 1 {
		t.Fatalf("sent %d upgrades, want 1", len(e.agents.sent))
	}
	u := e.agents.sent[0]
	f, _ := e.svc.repo.Lookup("0.2.0", "linux", "amd64")
	if u.GetVersion() != "0.2.0" || u.GetSha256() != f.SHA256 || u.GetSize() != uint64(f.Size) {
		t.Errorf("upgrade = %v", u)
	}
	if u.GetUrl() != "https://mon.example.com/dl/ovp-agent_0.2.0_linux_amd64" {
		t.Errorf("url = %q", u.GetUrl())
	}
}

func TestUpgradeURLIsRelativeWithoutPublicURL(t *testing.T) {
	e := newUpgradeEnv(t, true, "")
	if _, err := e.svc.Upgrade(context.Background(), 7, "v0.2.0"); err != nil { // "v" prefix is tolerated
		t.Fatal(err)
	}
	if got := e.agents.sent[0].GetUrl(); got != "/dl/ovp-agent_0.2.0_linux_amd64" {
		t.Errorf("url = %q", got)
	}
}

func TestUpgradeDefaultsToNewestAvailable(t *testing.T) {
	e := newUpgradeEnv(t, true, "")
	out, err := e.svc.Upgrade(context.Background(), 7, "")
	if err != nil || out.Version != "0.2.0" {
		t.Fatalf("outcome = %+v, %v", out, err)
	}
}

func TestUpgradeMapsArmToArmv7(t *testing.T) {
	e := newUpgradeEnv(t, true, "")
	e.dev.Arch = "arm" // Hello.arch is GOARCH
	if _, err := e.svc.Upgrade(context.Background(), 7, "0.2.0"); err != nil {
		t.Fatal(err)
	}
	if got := e.agents.sent[0].GetUrl(); got != "/dl/ovp-agent_0.2.0_linux_armv7" {
		t.Errorf("url = %q", got)
	}
}

func TestUpgradeRefusals(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(e *upgradeEnv)
		id      int64
		version string
		status  int
		code    string
	}{
		{"unknown device", nil, 99, "0.2.0", http.StatusNotFound, "not_found"},
		{"docker install", func(e *upgradeEnv) { e.dev.InstallType = "docker" }, 7, "0.2.0", http.StatusConflict, "managed_install"},
		{"offline", func(e *upgradeEnv) { e.agents.online = false }, 7, "0.2.0", http.StatusConflict, "device_offline"},
		{"dropped while sending", func(e *upgradeEnv) { e.agents.refuse = true }, 7, "0.2.0", http.StatusConflict, "device_offline"},
		{"garbage version", nil, 7, "latest", http.StatusBadRequest, "invalid_version"},
		{"older than the hub", nil, 7, "0.0.9", http.StatusBadRequest, "invalid_version"},
		{"same version", nil, 7, "0.1.0", http.StatusConflict, "already_up_to_date"},
		{"downgrade", func(e *upgradeEnv) { e.dev.AgentVersion = "0.3.0" }, 7, "0.2.0", http.StatusConflict, "already_up_to_date"},
		{"nothing newer", func(e *upgradeEnv) { e.dev.AgentVersion = "0.2.0" }, 7, "", http.StatusConflict, "already_up_to_date"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newUpgradeEnv(t, true, "")
			if tc.mutate != nil {
				tc.mutate(e)
			}
			_, err := e.svc.Upgrade(context.Background(), tc.id, tc.version)
			wantOpError(t, err, tc.status, tc.code)
			if len(e.agents.sent) != 0 {
				t.Errorf("an upgrade was sent despite the refusal")
			}
		})
	}
}

func publishAgent(gh *ghtest.Server, version string) {
	gh.Publish(version, map[string][]byte{
		"ovp-agent_" + version + "_linux_amd64.tar.gz": ghtest.TarGz(map[string][]byte{"ovp-agent": []byte("agent-" + version)}),
	})
}

func TestUpgradeFetchesFromGitHubOnDemand(t *testing.T) {
	e := newUpgradeEnv(t, true, "")
	publishAgent(e.gh, "0.3.0")
	out, err := e.svc.Upgrade(context.Background(), 7, "0.3.0")
	if err != nil || out.Version != "0.3.0" {
		t.Fatalf("outcome = %+v, %v", out, err)
	}
	f, ok := e.svc.repo.Lookup("0.3.0", "linux", "amd64")
	if !ok || e.agents.sent[0].GetSha256() != f.SHA256 {
		t.Errorf("fetched file not stored or wrong hash sent: %+v", f)
	}
}

func TestUpgradeDefaultUsesLatestKnownRelease(t *testing.T) {
	e := newUpgradeEnv(t, true, "")
	publishAgent(e.gh, "0.3.0")
	e.settings.SetSetting(context.Background(), KeyLatest, "0.3.0") // a previous check saw 0.3.0
	out, err := e.svc.Upgrade(context.Background(), 7, "")
	if err != nil || out.Version != "0.3.0" {
		t.Fatalf("outcome = %+v, %v", out, err)
	}
}

func TestUpgradeUnavailableVersion(t *testing.T) {
	e := newUpgradeEnv(t, true, "")
	publishAgent(e.gh, "0.3.0")
	_, err := e.svc.Upgrade(context.Background(), 7, "0.2.5") // GitHub's latest is 0.3.0, not 0.2.5
	wantOpError(t, err, http.StatusNotFound, "agent_unavailable")
}

func TestUpgradeNeverContactsGitHubWhenChecksDisabled(t *testing.T) {
	e := newUpgradeEnv(t, false, "")
	publishAgent(e.gh, "0.3.0")
	_, err := e.svc.Upgrade(context.Background(), 7, "0.3.0")
	wantOpError(t, err, http.StatusNotFound, "agent_unavailable")
	if n := len(e.gh.Requests()); n != 0 {
		t.Errorf("%d requests sent although update checks are disabled", n)
	}
	// Bundled versions still work offline.
	if _, err := e.svc.Upgrade(context.Background(), 7, "0.2.0"); err != nil {
		t.Errorf("bundled upgrade failed: %v", err)
	}
}

func TestUpgradeRejectsTamperedDownload(t *testing.T) {
	e := newUpgradeEnv(t, true, "")
	publishAgent(e.gh, "0.3.0")
	e.gh.Replace("ovp-agent_0.3.0_linux_amd64.tar.gz", ghtest.TarGz(map[string][]byte{"ovp-agent": []byte("evil")}))
	_, err := e.svc.Upgrade(context.Background(), 7, "0.3.0")
	wantOpError(t, err, http.StatusBadGateway, "download_failed")
	if len(e.agents.sent) != 0 {
		t.Error("a tampered agent must never be pushed")
	}
	if _, ok := e.svc.repo.Lookup("0.3.0", "linux", "amd64"); ok {
		t.Error("a tampered agent must never be stored")
	}
}

func TestUpgradeGitHubDown(t *testing.T) {
	e := newUpgradeEnv(t, true, "")
	e.gh.SetAPIStatus(http.StatusServiceUnavailable)
	_, err := e.svc.Upgrade(context.Background(), 7, "0.3.0")
	wantOpError(t, err, http.StatusBadGateway, "download_failed")
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./hub/update/ -run TestUpgrade`
Expected: 编译失败，`undefined: OpError`、`e.svc.Upgrade undefined`。

- [ ] **Step 3: 写实现**

`hub/update/upgrade.go`：

```go
package update

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/installtype"
	"github.com/tsix2019/omniviewplus/internal/semver"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

// OpError is a failure with an HTTP status and a stable machine-readable code.
type OpError struct {
	Status  int
	Code    string
	Message string
}

func (e *OpError) Error() string { return e.Code + ": " + e.Message }

func opError(status int, code, format string, args ...any) *OpError {
	return &OpError{Status: status, Code: code, Message: fmt.Sprintf(format, args...)}
}

// UpgradeOutcome is the response of POST /api/v1/devices/{id}/upgrade.
type UpgradeOutcome struct {
	DeviceID    int64  `json:"device_id"`
	FromVersion string `json:"from_version"`
	Version     string `json:"version"`
}

// Upgrade tells an online, binary-installed agent to upgrade itself. An empty
// version means the newest one the hub can provide. Errors are *OpError.
func (s *Service) Upgrade(ctx context.Context, deviceID int64, version string) (UpgradeOutcome, error) {
	dev, err := s.devices.GetDevice(ctx, deviceID)
	if errors.Is(err, store.ErrNotFound) {
		return UpgradeOutcome{}, opError(http.StatusNotFound, "not_found", "device %d does not exist", deviceID)
	}
	if err != nil {
		return UpgradeOutcome{}, err
	}
	if dev.InstallType != installtype.Binary {
		return UpgradeOutcome{}, opError(http.StatusConflict, "managed_install",
			"this agent was installed as %q and is upgraded by its package manager or image, not by the hub", dev.InstallType)
	}
	if !s.agents.Online(deviceID) {
		return UpgradeOutcome{}, opError(http.StatusConflict, "device_offline", "device %d is not connected", deviceID)
	}

	arch := ghrelease.ArchName(dev.Arch)
	target := strings.TrimPrefix(version, "v")
	if target == "" {
		target = s.defaultTarget(ctx, dev.OS, arch)
		if target == "" {
			return UpgradeOutcome{}, opError(http.StatusConflict, "already_up_to_date", "no newer agent version is available")
		}
	}
	if !semver.Valid(target) {
		return UpgradeOutcome{}, opError(http.StatusBadRequest, "invalid_version", "%q is not a version", version)
	}
	if semver.Compare(target, s.minVersion()) < 0 {
		return UpgradeOutcome{}, opError(http.StatusBadRequest, "invalid_version",
			"agent %s is older than this hub (%s) and is not offered", target, s.version)
	}
	if semver.Valid(dev.AgentVersion) && semver.Compare(target, dev.AgentVersion) <= 0 {
		return UpgradeOutcome{}, opError(http.StatusConflict, "already_up_to_date",
			"the agent already runs %s", dev.AgentVersion)
	}

	file, ok := s.repo.Lookup(target, dev.OS, arch)
	if !ok {
		if file, err = s.fetch(ctx, target, dev.OS, arch); err != nil {
			return UpgradeOutcome{}, err
		}
	}
	sent := s.agents.SendUpgrade(deviceID, &ovpv1.Upgrade{
		Version: file.Version,
		Url:     s.downloadURL(file.Name),
		Sha256:  file.SHA256,
		Size:    uint64(file.Size),
	})
	if !sent {
		return UpgradeOutcome{}, opError(http.StatusConflict, "device_offline", "device %d is not connected", deviceID)
	}
	return UpgradeOutcome{DeviceID: deviceID, FromVersion: dev.AgentVersion, Version: file.Version}, nil
}

// defaultTarget picks the newest version the hub can offer for goos/arch:
// the newest one in the repository, or the latest release seen by the update
// check when that is newer. "" means nothing is known.
func (s *Service) defaultTarget(ctx context.Context, goos, arch string) string {
	best := ""
	if f, ok := s.repo.Newest(goos, arch, s.minVersion()); ok {
		best = f.Version
	}
	if !s.enabled {
		return best
	}
	latest, _, err := s.settings.GetSetting(ctx, KeyLatest)
	if err == nil && semver.Valid(latest) && (best == "" || semver.Compare(latest, best) > 0) {
		best = latest
	}
	return best
}

// fetch gets a missing agent binary from GitHub. Only the latest release can
// be fetched, and only when update checks are enabled.
func (s *Service) fetch(ctx context.Context, version, goos, arch string) (AgentFile, error) {
	unavailable := opError(http.StatusNotFound, "agent_unavailable",
		"agent %s for %s/%s is not available on this hub", version, goos, arch)
	if !s.enabled {
		return AgentFile{}, unavailable
	}
	rel, err := s.gh.Latest(ctx)
	if err != nil {
		return AgentFile{}, opError(http.StatusBadGateway, "download_failed", "could not reach GitHub: %v", err)
	}
	if semver.Compare(rel.Version, version) != 0 {
		return AgentFile{}, unavailable
	}
	file, err := s.repo.Fetch(ctx, s.gh, rel, goos, arch)
	if err != nil {
		return AgentFile{}, opError(http.StatusBadGateway, "download_failed", "could not download agent %s: %v", version, err)
	}
	return file, nil
}

// downloadURL is the address an agent downloads name from: absolute when the
// hub knows its public URL, otherwise a path the agent resolves against its
// own hub address.
func (s *Service) downloadURL(name string) string {
	return strings.TrimRight(s.publicURL, "/") + "/dl/" + name
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./hub/update/`
Expected: 全部 PASS。

- [ ] **Step 5: 提交**

```bash
git add hub/update
git commit -m "feat(hub/update): push verified agent upgrades to online devices"
```

---

### Task 10: 两条 REST 路由、接口描述与契约测试

**Files:**
- Create: `hub/update/routes.go`
- Modify: `proto/openapi.yaml`（追加两个路径和三个 schema）
- Create: `proto/openapilint/lint_test.go`
- Test: `hub/update/routes_test.go`

**Interfaces:**
- Consumes:
  - Task 8/9 的 `(*Service).CheckNow(ctx) (Status, error)`、`ErrDisabled`、`(*Service).Upgrade(ctx, deviceID int64, version string) (UpgradeOutcome, error)`、`*OpError{Status, Code, Message}`
  - `(*api.Server).Handle(pattern string, min auth.Role, h api.HandlerFunc)`、`api.WriteJSON(w, status, v)`、`api.Error(status int, code, message string) error`、`api.DecodeJSON(r, v) error`、`(*api.Server).Audit(r, action, target string, detail any)`
  - `auth.RoleAdmin`、`auth.RoleOperator`
  - 测试装配用（规格 19.3）：`hubtest.New(t testing.TB, tweak ...func(*config.Config)) *hubtest.Env`、`Env{Server *api.Server; Store *store.Store; Clock *clock.Fake; Ingest *ingest.Hub; Config *config.Config; …}`、`(*Env).Do/DoRaw(role auth.Role, method, path string, body any) *hubtest.Response`、`(*Response).JSON(v any)`、`(*Response).ErrorCode() string`、`hubtest.Anonymous`、`hubtest.ReadOnly`、`hubtest.SpecPath() string`；`(*store.Store).CreateDevice/UpdateDeviceHello`、`ingest.NewToken(prefix) (plain, hash string)`、`ingest.PrefixDevice`、`ovpv1.ProtocolVersion`
- Produces: `func (s *Service) RegisterRoutes(srv *api.Server)`，注册：

| 路由 | 最低角色 | 请求体 | 成功响应 |
|---|---|---|---|
| `POST /api/v1/system/update-check` | admin | 无（Cookie 会话仍须带 `Content-Type: application/json`） | `200` + `UpdateStatus` |
| `POST /api/v1/devices/{id}/upgrade` | operator | `DeviceUpgradeRequest`：`{"version": "0.2.0"}`，`{}` 表示最新 | `202` + `DeviceUpgradeResponse` |

错误响应统一为 `{"error": {"code", "message"}}`；`update-check` 的专有错误码：`409 update_disabled`、`502 update_check_failed`；`upgrade` 的错误码见 Task 9 的表。审计动作：`system.update_check`、`device.upgrade`。

**关于测试里的登录**（已按计划 4 的 `proto/openapi.yaml` 与规格 19.3 核对）：
- 未初始化时，除 `/api/v1/setup` 外的所有 `/api/v1` 路由（包括本任务的两条）都返回 `409 setup_required`。`hubtest.New` 已经建好用户，测试不需要自己执行 setup 或登录。
- CSRF：Cookie 会话下的变更请求即使没有请求体也必须带 `Content-Type: application/json`。`update-check` 就是这样的空 POST（面板调用时要带这个头）；`hubtest` 的 `Do` 用 Bearer 令牌，不涉及 CSRF，并且对非 GET 请求自动带这个头。
- 路由测试只用共享测试装配包 `hub/hubtest`（计划 4 建立，规格 19.3），本计划不自带装配：
  - `env := hubtest.New(t)` 得到已有 `admin`、`operator`、`viewer` 三个用户的进程内服务端；在 `env.Server`（`*api.Server`）上注册本任务的路由；`env.Store`、`env.Ingest`、`env.Clock`（`*clock.Fake`）、`env.Config` 可直接使用。
  - `env.Do(role auth.Role, method, path string, body any) *hubtest.Response`，角色为 `auth.RoleViewer`/`RoleOperator`/`RoleAdmin`、`hubtest.ReadOnly`、`hubtest.Anonymous`；`Response{Status, Header, Body}`，另有 `.JSON(v)`、`.ErrorCode()`。`Do` 用 Bearer 令牌认证并按 `proto/openapi.yaml` 校验路径、方法、状态码和响应体，所以**必须先完成 Step 1（把路径写进描述）再写测试**。`DoRaw` 不校验。
  - `env.Ingest` 是真实对象但没有采集端连接，所有设备离线。因此经 `hubtest` 只测认证、角色、参数校验和 `device_offline`；「设备在线并收到 `Upgrade`」在 Task 9 的 `Service` 层测试里用本包的 `fakeAgents` 覆盖。

- [ ] **Step 1: 追加接口描述**

在 `proto/openapi.yaml` 的 `paths:` 下追加（缩进与文件中已有路径一致）：

```yaml
  /api/v1/system/update-check:
    post:
      operationId: checkForUpdate
      tags: [system]
      summary: Check GitHub for a newer release now
      description: >
        Admin only. Sends one plain HTTPS request to the GitHub Releases API
        (no device or user information), stores the result and returns it.
        The same object is exposed as `update` in `GET /api/v1/system/about`.
        There is no request body.
      responses:
        "200":
          description: Result of the check
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/UpdateStatus"
        "401":
          description: Not signed in
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Error"
        "403":
          description: Requires the admin role
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Error"
        "409":
          description: "`update_disabled`: update checks are turned off (`OVP_UPDATE_CHECK=false`)"
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Error"
        "502":
          description: "`update_check_failed`: GitHub could not be reached"
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Error"

  /api/v1/devices/{id}/upgrade:
    post:
      operationId: upgradeDeviceAgent
      tags: [devices]
      summary: Tell a device's agent to upgrade itself
      description: >
        Operator or admin. Works only for online agents installed as a plain
        binary. The agent downloads the new version from this hub, verifies
        it, restarts, and rolls back by itself if it cannot reconnect within
        60 seconds. The call returns as soon as the instruction is sent; the
        device's `agent_version` changes once the upgraded agent reconnects.
      parameters:
        - name: id
          in: path
          required: true
          schema:
            type: integer
            format: int64
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/DeviceUpgradeRequest"
      responses:
        "202":
          description: Upgrade instruction sent to the agent
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/DeviceUpgradeResponse"
        "400":
          description: "`invalid_version`: not a version, or older than this hub"
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Error"
        "401":
          description: Not signed in
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Error"
        "403":
          description: Requires the operator role
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Error"
        "404":
          description: "`not_found`: no such device. `agent_unavailable`: the hub has no agent binary for that version and platform"
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Error"
        "409":
          description: "`device_offline`, `managed_install` (Docker or package install) or `already_up_to_date`"
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Error"
        "502":
          description: "`download_failed`: fetching or verifying the agent from GitHub failed"
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Error"
```

在 `components:` → `schemas:` 下追加：

```yaml
    UpdateStatus:
      type: object
      additionalProperties: false
      required: [enabled, checked_at, latest, available, notes_url]
      properties:
        enabled:
          type: boolean
          description: False when update checks are turned off in the hub configuration.
        checked_at:
          type: integer
          format: int64
          description: Unix milliseconds of the last successful check; 0 if never checked.
        latest:
          type: string
          description: Latest released version without a "v" prefix; empty if unknown.
          example: "0.2.0"
        available:
          type: boolean
          description: True when `latest` is newer than the running hub.
        notes_url:
          type: string
          description: Release notes page of `latest`; empty if unknown.
          example: "https://github.com/tsix2019/omniviewplus/releases/tag/v0.2.0"
    DeviceUpgradeRequest:
      type: object
      additionalProperties: false
      properties:
        version:
          type: string
          description: >
            Target agent version, with or without a "v" prefix. Omit or leave
            empty for the newest version this hub can provide.
          example: "0.2.0"
    DeviceUpgradeResponse:
      type: object
      additionalProperties: false
      required: [device_id, from_version, version]
      properties:
        device_id:
          type: integer
          format: int64
        from_version:
          type: string
          description: Agent version before the upgrade.
          example: "0.1.0"
        version:
          type: string
          description: Version the agent was told to install.
          example: "0.2.0"
```

`#/components/schemas/Error` 是计划 4 定义的统一错误对象（规格第 11 节的 `{"error": {"code", "message"}}`；规格 19.3：公共组件名为 `Error`、`Limit`、`Cursor`，OpenAPI 版本 3.0，路径写全）。

- [ ] **Step 2: 写接口描述校验测试**

`proto/openapilint/lint_test.go`：

```go
// Package openapilint validates proto/openapi.yaml. CI runs it as the
// "OpenAPI lint" job.
package openapilint

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

func load(t *testing.T) *openapi3.T {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromFile(filepath.Join("..", "openapi.yaml"))
	if err != nil {
		t.Fatalf("load proto/openapi.yaml: %v", err)
	}
	return doc
}

func TestDocumentIsValidOpenAPI(t *testing.T) {
	if err := load(t).Validate(context.Background()); err != nil {
		t.Fatalf("proto/openapi.yaml is not valid: %v", err)
	}
}

func TestUpdateRoutesAreDescribed(t *testing.T) {
	doc := load(t)
	for _, path := range []string{"/api/v1/system/update-check", "/api/v1/devices/{id}/upgrade"} {
		item := doc.Paths.Find(path)
		if item == nil || item.Post == nil {
			t.Errorf("POST %s is missing from proto/openapi.yaml", path)
		}
	}
}
```

Run: `go test ./proto/openapilint/`
Expected: `ok  github.com/tsix2019/omniviewplus/proto/openapilint`。如果 `TestDocumentIsValidOpenAPI` 失败，按报错修正 Step 1 追加内容的缩进或引用名。

- [ ] **Step 3: 写失败的契约与角色测试**

`hub/update/routes_test.go`：

```go
package update

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/ghrelease/ghtest"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

const updateCheckPath = "/api/v1/system/update-check"

type apiEnv struct {
	*hubtest.Env
	gh *ghtest.Server
}

// newAPIEnv registers the update routes on a hubtest hub. The ingest hub of
// hubtest is real and has no agents connected, so every device is offline
// here; the path that actually pushes an upgrade is covered in upgrade_test.go.
func newAPIEnv(t *testing.T, enabled bool) *apiEnv {
	t.Helper()
	e := &apiEnv{Env: hubtest.New(t), gh: ghtest.New(t, testRepo)}
	e.gh.Publish("0.2.0", nil)
	New(Options{
		Settings: e.Store, Devices: e.Store, Agents: e.Ingest, Clock: e.Clock,
		Repo:    openRepo(t, map[string]string{"ovp-agent_0.2.0_linux_amd64": "agent-0.2.0"}),
		Enabled: enabled, Version: "0.1.0", PublicURL: "https://mon.example.com",
		GitHub: &ghrelease.Client{Repo: testRepo, HTTP: e.gh.Client()},
	}).RegisterRoutes(e.Server)
	return e
}

// addDevice stores a device that last said hello with the given install type.
func (e *apiEnv) addDevice(t *testing.T, name, installType string) int64 {
	t.Helper()
	ctx := context.Background()
	_, hash := ingest.NewToken(ingest.PrefixDevice)
	id, err := e.Store.CreateDevice(ctx, name, "", hash, "")
	if err != nil {
		t.Fatal(err)
	}
	hello := &ovpv1.Hello{Protocol: ovpv1.ProtocolVersion, AgentVersion: "0.1.0", InstallType: installType, Hostname: name, Os: "linux", Arch: "amd64"}
	if err := e.Store.UpdateDeviceHello(ctx, id, hello, "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	return id
}

func upgradeURL(id int64) string { return fmt.Sprintf("/api/v1/devices/%d/upgrade", id) }

// Do validates path, method, status and body against proto/openapi.yaml, so
// every Do call below is also a contract check.

func TestUpdateCheckContract(t *testing.T) {
	e := newAPIEnv(t, true)
	// No body: Do still sends Content-Type: application/json.
	resp := e.Do(auth.RoleAdmin, http.MethodPost, updateCheckPath, nil)
	if resp.Status != http.StatusOK {
		t.Fatalf("status = %d, body = %s", resp.Status, resp.Body)
	}
	var st Status
	resp.JSON(&st)
	if !st.Enabled || st.Latest != "0.2.0" || !st.Available || st.CheckedAt != e.Clock.Now().UnixMilli() ||
		st.NotesURL != "https://github.com/tsix2019/omniviewplus/releases/tag/v0.2.0" {
		t.Errorf("status = %+v", st)
	}
}

func TestUpdateCheckDisabledContract(t *testing.T) {
	e := newAPIEnv(t, false)
	resp := e.Do(auth.RoleAdmin, http.MethodPost, updateCheckPath, nil)
	if resp.Status != http.StatusConflict || resp.ErrorCode() != "update_disabled" {
		t.Fatalf("status = %d, body = %s", resp.Status, resp.Body)
	}
	if n := len(e.gh.Requests()); n != 0 {
		t.Errorf("%d requests reached GitHub although checks are disabled", n)
	}
}

func TestUpdateCheckGitHubDownContract(t *testing.T) {
	e := newAPIEnv(t, true)
	e.gh.SetAPIStatus(http.StatusServiceUnavailable)
	resp := e.Do(auth.RoleAdmin, http.MethodPost, updateCheckPath, nil)
	if resp.Status != http.StatusBadGateway || resp.ErrorCode() != "update_check_failed" {
		t.Fatalf("status = %d, body = %s", resp.Status, resp.Body)
	}
}

func TestDeviceUpgradeErrorContract(t *testing.T) {
	e := newAPIEnv(t, true)
	binary := e.addDevice(t, "web-1", "binary")
	docker := e.addDevice(t, "web-2", "docker")

	resp := e.Do(auth.RoleOperator, http.MethodPost, upgradeURL(999999), map[string]string{})
	if resp.Status != http.StatusNotFound || resp.ErrorCode() != "not_found" {
		t.Errorf("unknown device: %d %s", resp.Status, resp.Body)
	}

	// "abc" is not a valid path parameter, so skip contract validation.
	resp = e.DoRaw(auth.RoleOperator, http.MethodPost, "/api/v1/devices/abc/upgrade", map[string]string{})
	if resp.Status != http.StatusNotFound || resp.ErrorCode() != "not_found" {
		t.Errorf("non-numeric id: %d %s", resp.Status, resp.Body)
	}

	// The body is required and must be JSON. DoRaw, because the request
	// itself violates the description.
	resp = e.DoRaw(auth.RoleOperator, http.MethodPost, upgradeURL(binary), "{not json")
	if resp.Status != http.StatusBadRequest {
		t.Errorf("malformed body: %d %s", resp.Status, resp.Body)
	}

	resp = e.Do(auth.RoleOperator, http.MethodPost, upgradeURL(docker), map[string]string{"version": "0.2.0"})
	if resp.Status != http.StatusConflict || resp.ErrorCode() != "managed_install" {
		t.Errorf("managed install: %d %s", resp.Status, resp.Body)
	}

	// No agent is connected to the ingest hub of hubtest.
	resp = e.Do(auth.RoleOperator, http.MethodPost, upgradeURL(binary), map[string]string{"version": "0.2.0"})
	if resp.Status != http.StatusConflict || resp.ErrorCode() != "device_offline" {
		t.Errorf("offline device: %d %s", resp.Status, resp.Body)
	}
	resp = e.Do(auth.RoleOperator, http.MethodPost, upgradeURL(binary), map[string]string{})
	if resp.Status != http.StatusConflict || resp.ErrorCode() != "device_offline" {
		t.Errorf("offline device, empty object: %d %s", resp.Status, resp.Body)
	}
}

func TestUpdateRouteRoles(t *testing.T) {
	e := newAPIEnv(t, true)
	upgrade := upgradeURL(e.addDevice(t, "web-1", "binary"))
	body := map[string]string{"version": "0.2.0"}

	for _, path := range []string{updateCheckPath, upgrade} {
		if resp := e.Do(hubtest.Anonymous, http.MethodPost, path, body); resp.Status != http.StatusUnauthorized {
			t.Errorf("anonymous POST %s = %d, want 401", path, resp.Status)
		}
		for _, role := range []auth.Role{hubtest.ReadOnly, auth.RoleViewer} {
			if resp := e.Do(role, http.MethodPost, path, body); resp.Status != http.StatusForbidden {
				t.Errorf("%s POST %s = %d, want 403", role, path, resp.Status)
			}
		}
	}

	if resp := e.Do(auth.RoleOperator, http.MethodPost, updateCheckPath, nil); resp.Status != http.StatusForbidden {
		t.Errorf("operator POST update-check = %d, want 403", resp.Status)
	}
	// Operators and admins pass the role check; the device is offline, so
	// they get the business error rather than 403.
	for _, role := range []auth.Role{auth.RoleOperator, auth.RoleAdmin} {
		if resp := e.Do(role, http.MethodPost, upgrade, body); resp.ErrorCode() != "device_offline" {
			t.Errorf("%s POST upgrade = %d %s, want 409 device_offline", role, resp.Status, resp.Body)
		}
	}

	if n := len(e.gh.Requests()); n != 0 {
		t.Errorf("GitHub was contacted %d times; refused requests must not trigger a check", n)
	}
	if resp := e.Do(auth.RoleAdmin, http.MethodPost, updateCheckPath, nil); resp.Status != http.StatusOK {
		t.Errorf("admin POST update-check = %d %s, want 200", resp.Status, resp.Body)
	}
}

// The 202 response cannot be produced through hubtest (no device is ever
// online there), so its shape is checked against the description directly.
// upgrade_test.go covers the behaviour that produces it.
func TestUpgradeOutcomeMatchesSpec(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromFile(hubtest.SpecPath())
	if err != nil {
		t.Fatalf("load openapi.yaml: %v", err)
	}
	item := doc.Paths.Find("/api/v1/devices/{id}/upgrade")
	if item == nil || item.Post == nil {
		t.Fatal("openapi.yaml has no POST /api/v1/devices/{id}/upgrade")
	}
	ref := item.Post.Responses.Status(http.StatusAccepted)
	if ref == nil || ref.Value == nil || ref.Value.Content.Get("application/json") == nil {
		t.Fatal("openapi.yaml documents no JSON 202 response for the upgrade route")
	}
	raw, _ := json.Marshal(UpgradeOutcome{DeviceID: 7, FromVersion: "0.1.0", Version: "0.2.0"})
	var v any
	json.Unmarshal(raw, &v)
	if err := ref.Value.Content.Get("application/json").Schema.Value.VisitJSON(v); err != nil {
		t.Fatalf("UpgradeOutcome does not match DeviceUpgradeResponse: %v\n%s", err, raw)
	}
}
```

推送升级成功的路径（设备在线、`SendUpgrade` 被调用、返回 `UpgradeOutcome`、`invalid_version`、`already_up_to_date`、`agent_unavailable`、`download_failed`）不经过 `hubtest`：`hubtest` 的 `Ingest` 没有采集端连接。这些由 Task 9 的 `upgrade_test.go` 在 `Service` 层用本包自己的 `fakeAgents`（实现 `Agents` 接口）覆盖。

- [ ] **Step 4: 运行测试确认失败**

Run: `go test ./hub/update/ -run "Contract|Roles|MatchesSpec"`
Expected: 编译失败，`RegisterRoutes undefined`。

- [ ] **Step 5: 写实现**

`hub/update/routes.go`：

```go
package update

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
)

// RegisterRoutes adds the update routes to the REST API.
func (s *Service) RegisterRoutes(srv *api.Server) {
	srv.Handle("POST /api/v1/system/update-check", auth.RoleAdmin, func(w http.ResponseWriter, r *http.Request) error {
		st, err := s.CheckNow(r.Context())
		if errors.Is(err, ErrDisabled) {
			return api.Error(http.StatusConflict, "update_disabled", "update checks are turned off in the hub configuration")
		}
		if err != nil {
			return api.Error(http.StatusBadGateway, "update_check_failed", "could not check GitHub for updates: "+err.Error())
		}
		srv.Audit(r, "system.update_check", "system", map[string]any{"latest": st.Latest})
		api.WriteJSON(w, http.StatusOK, st)
		return nil
	})

	srv.Handle("POST /api/v1/devices/{id}/upgrade", auth.RoleOperator, func(w http.ResponseWriter, r *http.Request) error {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			return api.Error(http.StatusNotFound, "not_found", "no such device")
		}
		var req struct {
			Version string `json:"version"`
		}
		if err := api.DecodeJSON(r, &req); err != nil {
			return err
		}
		out, err := s.Upgrade(r.Context(), id, req.Version)
		var op *OpError
		if errors.As(err, &op) {
			return api.Error(op.Status, op.Code, op.Message)
		}
		if err != nil {
			return err
		}
		srv.Audit(r, "device.upgrade", "device:"+strconv.FormatInt(id, 10),
			map[string]any{"from_version": out.FromVersion, "version": out.Version})
		api.WriteJSON(w, http.StatusAccepted, out)
		return nil
	})
}
```

- [ ] **Step 6: 运行测试确认通过**

Run: `go test ./hub/update/ ./proto/openapilint/`
Expected: 两个包都 `ok`。

常见失败与处理：
- `Do` 报「响应不符合 openapi.yaml」：对照 Step 1 追加的 schema 与 `Status`、`UpgradeOutcome` 的 JSON 字段修正其中一方；不要为了通过而改用 `DoRaw`。
- 导入环（`hub/hubtest` 不导入 `hub/update`，正常不会出现）：若后续计划让 `hubtest` 依赖了本包，把 `routes_test.go` 改为 `package update_test` 并把用到的包内辅助函数导出到 `export_test.go`。
- `DecodeJSON` 对空请求体报错属于预期行为：`upgrade` 的请求体是必填的，客户端至少发送 `{}`。

- [ ] **Step 7: 提交**

```bash
git add hub/update proto/openapi.yaml proto/openapilint
git commit -m "feat(hub/update): add update-check and device upgrade routes"
```

---

### Task 11: `install.sh`

**Files:**
- Create: `hub/installer/install.sh`
- Create: `hub/installer/scripts.go`
- Test: `hub/installer/installsh_test.go`

**Interfaces:**
- Consumes: `ghrelease.ArchName(goarch string) string`、`ghtest.TarGz(files map[string][]byte) []byte`（仅测试）。
- Produces:
  - `hub/installer/install.sh`：模板，唯一占位符 `@@HUB_URL@@`。
  - `func render(script, hubURL string) string`（包内）：把占位符替换为服务端地址。
  - 包内变量 `installSh string`（`//go:embed`）。
  - 脚本的命令行约定（Task 13 的处理器和面板的安装命令依赖它）：`--hub URL`、`--token T`、`--enroll-token T`、`--name N`、`--github-mirror URL`、`--no-service`、`--uninstall`、`--dry-run`、`--help`；每个带值参数同时接受 `--opt value` 和 `--opt=value`。
  - 脚本对 `/dl/` 的使用约定：先取 `<hub>/dl/SHA256SUMS`，在其中找文件名以 `_<os>_<arch>` 结尾的最后一行（服务端按版本升序输出，所以是最新版本），下载同名文件并校验。

设计要点：
- 脚本只用 POSIX sh 特性，要在 dash 和 busybox ash（OpenWrt、Alpine）上运行；不用 `local`、数组、`[[ ]]`、`pipefail`。
- 下载工具按 `curl` → `wget` → `uclient-fetch` 依次尝试；SHA-256 按 `sha256sum` → `shasum -a 256` → `openssl dgst` 依次尝试。
- 服务端下载失败（连不上、没有对应文件）时回退到 GitHub Releases 的 `releases/latest/download/`；`--github-mirror` 给地址加前缀 `<mirror>/https://github.com/...`。**校验不通过不回退，直接失败。**
- 脚本只负责下载、校验、调用（规格 7.7）：把二进制下载到临时目录，校验后运行 `<tmp>/ovp-agent install --hub … --token …|--enroll-token … [--name …] [--github-mirror …]`。把自身复制到最终位置（systemd、OpenRC：`/opt/ovp-agent/ovp-agent` 加 `/usr/local/bin/ovp-agent` 符号链接；launchd：`/usr/local/bin/ovp-agent`；procd：`/usr/bin/ovp-agent`）、设置属主、注册服务都由 `ovp-agent install` 完成。脚本自己检测服务管理器仅用于输出提示。
- `--no-service` 不调用 `ovp-agent install`（它的职责是注册服务），由脚本把二进制放到 `/usr/local/bin/ovp-agent`（OpenWrt 为 `/usr/bin/ovp-agent`）。
- `--uninstall` 依次在 `/opt/ovp-agent`、`/usr/local/bin`、`/usr/bin` 找已安装的 `ovp-agent`，运行它的 `uninstall`，再清掉可能残留的文件与符号链接。
- 环境变量 `OVP_INSTALL_DIR` 改变 `--no-service` 的落盘目录和 `--uninstall` 的查找目录，设置后不要求 root；测试靠它在临时目录里运行。它不影响 `ovp-agent install` 的目标位置。
- 临时目录若挂载为 `noexec`，下载的文件无法运行；报错信息会提示改用 `TMPDIR`。
- MIPS 的大小端：`uname -m` 对两者都返回 `mips`，脚本读 `/bin/sh` 的 ELF 头第 6 字节判断（1 小端，2 大端）。

- [ ] **Step 1: 写失败的测试**

`hub/installer/installsh_test.go`：

```go
package installer

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/ghrelease/ghtest"
)

// A stand-in for ovp-agent: logs its arguments and prints a version line.
const fakeAgentSh = `#!/bin/sh
printf '%s\n' "$*" >> "$OVP_FAKE_LOG"
echo "ovp-agent 9.9.9"
`

func hexSum(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// platform returns the <os>_<arch> suffix install.sh must detect on this machine.
func platform() string {
	return runtime.GOOS + "_" + ghrelease.ArchName(runtime.GOARCH)
}

type shRun struct {
	code       int
	out        string
	installDir string
	log        string // arguments the fake agent was called with, one call per line
}

func runInstallSh(t *testing.T, hubURL string, args ...string) shRun {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("install.sh targets Linux and macOS; Windows uses install.ps1")
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh not found")
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "install.sh")
	if err := os.WriteFile(script, []byte(render(installSh, hubURL)), 0o755); err != nil {
		t.Fatal(err)
	}
	r := shRun{installDir: filepath.Join(dir, "bin")}
	logPath := filepath.Join(dir, "agent.log")
	cmd := exec.Command(sh, append([]string{script}, args...)...)
	cmd.Env = append(os.Environ(), "OVP_INSTALL_DIR="+r.installDir, "OVP_FAKE_LOG="+logPath)
	out, err := cmd.CombinedOutput()
	r.out = string(out)
	if ee, ok := err.(*exec.ExitError); ok {
		r.code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(logPath); err == nil {
		r.log = string(b)
	}
	return r
}

// fakeHub serves the given files under /dl/.
func fakeHub(t *testing.T, files map[string][]byte) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, ok := files[strings.TrimPrefix(r.URL.Path, "/dl/")]
		if !ok || !strings.HasPrefix(r.URL.Path, "/dl/") {
			http.NotFound(w, r)
			return
		}
		w.Write(data)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestInstallShFromHub(t *testing.T) {
	agent := []byte(fakeAgentSh)
	newest := "ovp-agent_9.9.9_" + platform()
	sums := fmt.Sprintf("%s  ovp-agent_9.9.8_%s\n%s  %s\n%s  ovp-agent_9.9.9_plan9_vax\n",
		strings.Repeat("0", 64), platform(), hexSum(agent), newest, strings.Repeat("1", 64))
	hub := fakeHub(t, map[string][]byte{"SHA256SUMS": []byte(sums), newest: agent})

	r := runInstallSh(t, hub.URL, "--token", "tok-123", "--name=web 1")
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	// The script only downloads, verifies and calls "ovp-agent install" from
	// the temporary copy; copying the binary into place is the agent's job.
	if _, err := os.Stat(r.installDir); !os.IsNotExist(err) {
		t.Error("the script must not copy the binary itself when a service is registered")
	}
	// The hub address rendered into the script is used when --hub is omitted.
	want := "install --hub " + hub.URL + " --token tok-123 --name web 1"
	if !strings.Contains(r.log, want+"\n") {
		t.Errorf("agent was not asked to register the service.\nwant line: %s\ngot:\n%s", want, r.log)
	}
	if strings.Contains(r.out, "tok-123") {
		t.Error("the token must not be echoed")
	}
}

func TestInstallShRejectsTamperedDownload(t *testing.T) {
	name := "ovp-agent_9.9.9_" + platform()
	sums := hexSum([]byte(fakeAgentSh)) + "  " + name + "\n"
	hub := fakeHub(t, map[string][]byte{"SHA256SUMS": []byte(sums), name: []byte("#!/bin/sh\necho pwned\n")})

	r := runInstallSh(t, hub.URL, "--token", "tok-123")
	if r.code == 0 || !strings.Contains(r.out, "SHA-256 mismatch") {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if _, err := os.Stat(filepath.Join(r.installDir, "ovp-agent")); !os.IsNotExist(err) {
		t.Fatal("a tampered binary must not be installed")
	}
	if r.log != "" {
		t.Fatalf("a tampered binary must not be executed, but it ran: %s", r.log)
	}
}

func TestInstallShFallsBackToGitHubThroughMirror(t *testing.T) {
	hub := fakeHub(t, nil) // hub has no agent files
	archiveName := "ovp-agent_9.9.9_" + platform() + ".tar.gz"
	archive := ghtest.TarGz(map[string][]byte{"ovp-agent": []byte(fakeAgentSh), "LICENSE": []byte("x")})
	sums := hexSum(archive) + "  " + archiveName + "\n" + strings.Repeat("2", 64) + "  SHA256SUMS.sig\n"
	const base = "/https://github.com/tsix2019/omniviewplus/releases/latest/download/"
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case base + "SHA256SUMS":
			w.Write([]byte(sums))
		case base + archiveName:
			w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	defer mirror.Close()

	r := runInstallSh(t, hub.URL, "--no-service", "--github-mirror", mirror.URL+"/")
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	bin := filepath.Join(r.installDir, "ovp-agent")
	if b, _ := os.ReadFile(bin); string(b) != fakeAgentSh {
		t.Fatal("binary from the GitHub archive was not installed")
	}
	if info, err := os.Stat(bin); err != nil || info.Mode().Perm()&0o111 == 0 {
		t.Error("installed binary is not executable")
	}
	if strings.Contains(r.log, "install") {
		t.Errorf("--no-service must skip service registration, got: %s", r.log)
	}
}

func TestInstallShDryRunChangesNothing(t *testing.T) {
	r := runInstallSh(t, "", "--hub", "https://mon.example.com/", "--enroll-token", "enr-secret", "--dry-run")
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	for _, want := range []string{"[dry-run]", strings.Replace(platform(), "_", "/", 1), "https://mon.example.com/dl/SHA256SUMS"} {
		if !strings.Contains(r.out, want) {
			t.Errorf("dry-run output lacks %q:\n%s", want, r.out)
		}
	}
	if strings.Contains(r.out, "enr-secret") {
		t.Error("dry-run must not print the token")
	}
	if _, err := os.Stat(r.installDir); !os.IsNotExist(err) {
		t.Error("dry-run created the install directory")
	}
}

func TestInstallShUninstall(t *testing.T) {
	// Install first, then uninstall with the same install dir.
	agent := []byte(fakeAgentSh)
	name := "ovp-agent_9.9.9_" + platform()
	hub := fakeHub(t, map[string][]byte{"SHA256SUMS": []byte(hexSum(agent) + "  " + name + "\n"), name: agent})
	r := runInstallSh(t, hub.URL, "--no-service")
	if r.code != 0 {
		t.Fatalf("install: exit %d\n%s", r.code, r.out)
	}

	sh, _ := exec.LookPath("sh")
	script := filepath.Join(t.TempDir(), "install.sh")
	os.WriteFile(script, []byte(render(installSh, hub.URL)), 0o755)
	logPath := filepath.Join(t.TempDir(), "agent.log")
	cmd := exec.Command(sh, script, "--uninstall")
	cmd.Env = append(os.Environ(), "OVP_INSTALL_DIR="+r.installDir, "OVP_FAKE_LOG="+logPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("uninstall: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(r.installDir, "ovp-agent")); !os.IsNotExist(err) {
		t.Error("binary still present after --uninstall")
	}
	if b, _ := os.ReadFile(logPath); !strings.Contains(string(b), "uninstall\n") {
		t.Errorf("ovp-agent uninstall was not called: %q", b)
	}
}

func TestInstallShArgumentErrors(t *testing.T) {
	for name, args := range map[string][]string{
		"unknown flag":  {"--hub", "https://x.example", "--token", "t", "--frobnicate"},
		"missing value": {"--hub"},
		"no hub":        {"--token", "t"},
		"no token":      {"--hub", "https://x.example"},
		"bad scheme":    {"--hub", "ftp://x.example", "--token", "t"},
	} {
		r := runInstallSh(t, "", args...)
		if r.code == 0 || !strings.Contains(r.out, "ovp-install: error:") {
			t.Errorf("%s: exit %d, output:\n%s", name, r.code, r.out)
		}
	}
}

func TestRenderReplacesPlaceholder(t *testing.T) {
	out := render(installSh, "https://mon.example.com")
	if strings.Contains(out, "@@HUB_URL@@") || !strings.Contains(out, "HUB_DEFAULT='https://mon.example.com'") {
		t.Fatal("placeholder was not rendered")
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./hub/installer/`
Expected: 编译失败，`undefined: render`、`undefined: installSh`。

- [ ] **Step 3: 写脚本**

`hub/installer/install.sh`：

```sh
#!/bin/sh
# OmniViewPlus agent installer for Linux and macOS.
# POSIX sh: runs under dash and busybox ash (OpenWrt, Alpine).
#
#   curl -fsSL https://<hub>/install.sh | sh -s -- --hub https://<hub> --token <token>
#
# https://github.com/tsix2019/omniviewplus
set -eu

# Filled in by the hub when it serves this script; empty when run from a plain copy.
HUB_DEFAULT='@@HUB_URL@@'
case "$HUB_DEFAULT" in @@*) HUB_DEFAULT='' ;; esac

REPO='tsix2019/omniviewplus'
# Where --no-service puts the binary. When a service is registered,
# "ovp-agent install" copies itself to its own location instead
# (/opt/ovp-agent on systemd and OpenRC). Set after the system is detected.
INSTALL_DIR=''
BIN=''

HUB=''
TOKEN=''
ENROLL=''
NAME=''
MIRROR=''
NO_SERVICE=0
UNINSTALL=0
DRY_RUN=0
TMP=''
OS=''
ARCH=''
INIT=''

log() { printf 'ovp-install: %s\n' "$*"; }
die() {
  printf 'ovp-install: error: %s\n' "$*" >&2
  exit 1
}

usage() {
  cat <<'EOF'
Usage: install.sh [options]

  --hub URL             hub address, e.g. https://mon.example.com
  --token TOKEN         device token
  --enroll-token TOKEN  enrollment token (one command for many machines)
  --name NAME           display name used when the device first registers
  --github-mirror URL   prefix for GitHub downloads when the hub has no binary
  --no-service          install the binary only, do not register a service
  --uninstall           remove the service and the binary
  --dry-run             print what would be done without changing anything
  -h, --help            show this help
EOF
}

need_value() {
  [ "$2" -ge 2 ] || die "$1 needs a value"
}

while [ $# -gt 0 ]; do
  case "$1" in
    --hub) need_value "$1" $#; HUB="$2"; shift 2 ;;
    --hub=*) HUB="${1#*=}"; shift ;;
    --token) need_value "$1" $#; TOKEN="$2"; shift 2 ;;
    --token=*) TOKEN="${1#*=}"; shift ;;
    --enroll-token) need_value "$1" $#; ENROLL="$2"; shift 2 ;;
    --enroll-token=*) ENROLL="${1#*=}"; shift ;;
    --name) need_value "$1" $#; NAME="$2"; shift 2 ;;
    --name=*) NAME="${1#*=}"; shift ;;
    --github-mirror) need_value "$1" $#; MIRROR="$2"; shift 2 ;;
    --github-mirror=*) MIRROR="${1#*=}"; shift ;;
    --no-service) NO_SERVICE=1; shift ;;
    --uninstall) UNINSTALL=1; shift ;;
    --dry-run) DRY_RUN=1; shift ;;
    -h | --help) usage; exit 0 ;;
    *) die "unknown option: $1 (see --help)" ;;
  esac
done

[ -n "$HUB" ] || HUB="$HUB_DEFAULT"
HUB="${HUB%/}"
MIRROR="${MIRROR%/}"

detect_os() {
  case "$(uname -s)" in
    Linux) OS=linux ;;
    Darwin) OS=darwin ;;
    *) die "unsupported operating system: $(uname -s) (on Windows use install.ps1)" ;;
  esac
}

# Prints byte 6 of /bin/sh's ELF header: 1 = little endian, 2 = big endian.
elf_endian() {
  b=$(dd if=/bin/sh bs=1 skip=5 count=1 2>/dev/null | od -An -tu1 2>/dev/null | tr -d ' \n') || b=''
  if [ -z "$b" ]; then
    b=$(dd if=/bin/sh bs=1 skip=5 count=1 2>/dev/null | hexdump -e '1/1 "%d"' 2>/dev/null) || b=''
  fi
  printf '%s' "$b"
}

detect_arch() {
  machine=$(uname -m)
  case "$machine" in
    x86_64 | amd64) ARCH=amd64 ;;
    aarch64 | arm64) ARCH=arm64 ;;
    armv7* | armv8l) ARCH=armv7 ;;
    i386 | i486 | i586 | i686) ARCH=386 ;;
    riscv64) ARCH=riscv64 ;;
    mipsel | mipsle) ARCH=mipsle ;;
    mips)
      case "$(elf_endian)" in
        1) ARCH=mipsle ;;
        2) ARCH=mips ;;
        *) die "cannot tell whether this MIPS system is big or little endian" ;;
      esac
      ;;
    *) die "unsupported architecture: $machine" ;;
  esac
  if [ "$OS" = darwin ]; then
    case "$ARCH" in
      amd64 | arm64) ;;
      *) die "unsupported architecture on macOS: $machine" ;;
    esac
  fi
}

detect_init() {
  if [ "$OS" = darwin ]; then
    INIT=launchd
  elif [ -d /run/systemd/system ]; then
    INIT=systemd
  elif [ -x /sbin/procd ] || [ -f /etc/openwrt_release ]; then
    INIT=procd
  elif command -v rc-service >/dev/null 2>&1 || [ -x /sbin/openrc-run ]; then
    INIT=openrc
  else
    INIT=none
  fi
}

# fetch URL DEST
fetch() {
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL -o "$2" "$1"
  elif command -v wget >/dev/null 2>&1; then
    wget -q -O "$2" "$1"
  elif command -v uclient-fetch >/dev/null 2>&1; then
    uclient-fetch -q -O "$2" "$1"
  else
    die "need curl, wget or uclient-fetch to download files"
  fi
}

# sha256_of FILE
sha256_of() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | cut -d ' ' -f 1
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | cut -d ' ' -f 1
  elif command -v openssl >/dev/null 2>&1; then
    openssl dgst -sha256 "$1" | sed 's/^.*= *//'
  else
    die "need sha256sum, shasum or openssl to verify downloads"
  fi
}

# verify FILE WANT_HEX
verify() {
  got=$(sha256_of "$1")
  [ "$got" = "$2" ] || die "SHA-256 mismatch for $(basename "$1"): want $2, got $got"
}

# pick_line SUMS_FILE SUFFIX_REGEX
# Prints the last "<hash>  ovp-agent_<version>_<suffix>" line, i.e. the newest version.
pick_line() {
  grep -E "^[0-9a-f]{64}  ovp-agent_[^ /]+_$2\$" "$1" | tail -n 1
}

from_hub() {
  fetch "$HUB/dl/SHA256SUMS" "$TMP/hub.sums" 2>/dev/null || return 1
  line=$(pick_line "$TMP/hub.sums" "${OS}_${ARCH}") || line=''
  [ -n "$line" ] || return 1
  want=${line%% *}
  file=${line##* }
  fetch "$HUB/dl/$file" "$TMP/ovp-agent" || return 1
  verify "$TMP/ovp-agent" "$want"
  log "downloaded $file from $HUB"
}

github_base() {
  base="https://github.com/$REPO/releases/latest/download"
  if [ -n "$MIRROR" ]; then
    base="$MIRROR/$base"
  fi
  printf '%s' "$base"
}

from_github() {
  base=$(github_base)
  fetch "$base/SHA256SUMS" "$TMP/gh.sums" || return 1
  line=$(pick_line "$TMP/gh.sums" "${OS}_${ARCH}\\.tar\\.gz") || line=''
  [ -n "$line" ] || return 1
  want=${line%% *}
  file=${line##* }
  fetch "$base/$file" "$TMP/$file" || return 1
  verify "$TMP/$file" "$want"
  mkdir "$TMP/x"
  tar -xzf "$TMP/$file" -C "$TMP/x" || die "could not unpack $file"
  [ -f "$TMP/x/ovp-agent" ] || die "$file does not contain ovp-agent"
  mv "$TMP/x/ovp-agent" "$TMP/ovp-agent"
  log "downloaded $file from GitHub Releases"
}

# Prints the path of an installed ovp-agent, if there is one.
find_installed() {
  if [ -n "${OVP_INSTALL_DIR:-}" ]; then
    set -- "$BIN"
  else
    set -- /opt/ovp-agent/ovp-agent /usr/local/bin/ovp-agent /usr/bin/ovp-agent
  fi
  for f in "$@"; do
    if [ -x "$f" ]; then
      printf '%s' "$f"
      return 0
    fi
  done
  return 1
}

detect_os
detect_arch
detect_init
log "system: $OS/$ARCH, service manager: $INIT"

if [ -n "${OVP_INSTALL_DIR:-}" ]; then
  INSTALL_DIR="$OVP_INSTALL_DIR"
elif [ "$INIT" = procd ]; then
  INSTALL_DIR=/usr/bin
else
  INSTALL_DIR=/usr/local/bin
fi
BIN="$INSTALL_DIR/ovp-agent"

if [ "$UNINSTALL" -eq 1 ]; then
  installed=$(find_installed) || installed=''
  if [ "$DRY_RUN" -eq 1 ]; then
    log "[dry-run] ${installed:-ovp-agent (not found)} uninstall"
    log "[dry-run] remove leftover ovp-agent files"
    exit 0
  fi
  if [ -n "$installed" ]; then
    "$installed" uninstall || log "removing the service reported an error; continuing"
  fi
  if [ -n "${OVP_INSTALL_DIR:-}" ]; then
    rm -f "$BIN"
  else
    rm -f /usr/local/bin/ovp-agent /usr/bin/ovp-agent /opt/ovp-agent/ovp-agent /opt/ovp-agent/ovp-agent.bak
    rmdir /opt/ovp-agent 2>/dev/null || true
  fi
  log "ovp-agent removed"
  exit 0
fi

[ -n "$HUB" ] || die "--hub is required"
case "$HUB" in
  http://* | https://*) ;;
  *) die "--hub must start with http:// or https://" ;;
esac
if [ "$NO_SERVICE" -eq 0 ] && [ -z "$TOKEN" ] && [ -z "$ENROLL" ]; then
  die "one of --token or --enroll-token is required"
fi

if [ "$DRY_RUN" -eq 1 ]; then
  log "[dry-run] download $HUB/dl/SHA256SUMS and the newest ovp-agent for ${OS}_${ARCH}"
  log "[dry-run] if the hub has none: $(github_base)/"
  log "[dry-run] verify SHA-256"
  if [ "$NO_SERVICE" -eq 1 ]; then
    log "[dry-run] copy the binary to $BIN, skip service registration (--no-service)"
  else
    log "[dry-run] run the downloaded binary: ovp-agent install --hub $HUB (token not shown), service manager: $INIT"
  fi
  exit 0
fi

if [ -z "${OVP_INSTALL_DIR:-}" ] && [ "$(id -u)" -ne 0 ]; then
  die "please run as root, for example: curl -fsSL $HUB/install.sh | sudo sh -s -- ..."
fi

TMP=$(mktemp -d 2>/dev/null || mktemp -d -t ovp-install.XXXXXX)
trap 'rm -rf "$TMP"' EXIT
trap 'exit 1' INT TERM

if ! from_hub; then
  log "the hub has no ovp-agent for ${OS}_${ARCH}; trying GitHub Releases"
  from_github || die "could not download ovp-agent for ${OS}_${ARCH}"
fi

chmod 0755 "$TMP/ovp-agent"
"$TMP/ovp-agent" version >/dev/null 2>&1 ||
  die "the downloaded binary does not run here ($OS/$ARCH); if $TMP is mounted noexec, set TMPDIR to another directory"

if [ "$NO_SERVICE" -eq 1 ]; then
  mkdir -p "$INSTALL_DIR"
  cp "$TMP/ovp-agent" "$BIN.new"
  chmod 0755 "$BIN.new"
  mv -f "$BIN.new" "$BIN"
  log "installed $BIN; skipping service registration (--no-service)"
  exit 0
fi

# "ovp-agent install" copies the binary to its final location, sets the
# owner and registers the service.
set -- install --hub "$HUB"
[ -z "$TOKEN" ] || set -- "$@" --token "$TOKEN"
[ -z "$ENROLL" ] || set -- "$@" --enroll-token "$ENROLL"
[ -z "$NAME" ] || set -- "$@" --name "$NAME"
[ -z "$MIRROR" ] || set -- "$@" --github-mirror "$MIRROR"
"$TMP/ovp-agent" "$@"
log "ovp-agent is registered with $INIT and will appear on the hub within 30 seconds"
```

`hub/installer/scripts.go`：

```go
// Package installer serves the agent install scripts and the agent binaries
// they download.
package installer

import (
	_ "embed"
	"strings"
)

// hubPlaceholder is replaced with the hub's own address when a script is served.
const hubPlaceholder = "@@HUB_URL@@"

//go:embed install.sh
var installSh string

func render(script, hubURL string) string {
	return strings.ReplaceAll(script, hubPlaceholder, hubURL)
}
```

- [ ] **Step 4: 运行测试确认通过**

Run（Linux 或 macOS；Windows 上这些测试会跳过，需在 WSL 或 CI 中运行）: `go test ./hub/installer/ -v -run "InstallSh|Render"`
Expected: `TestInstallShFromHub`、`TestInstallShRejectsTamperedDownload`、`TestInstallShFallsBackToGitHubThroughMirror`、`TestInstallShDryRunChangesNothing`、`TestInstallShUninstall`、`TestInstallShArgumentErrors`、`TestRenderReplacesPlaceholder` 全部 PASS。

- [ ] **Step 5: 用 shellcheck 和 dash 检查**

Run: `shellcheck -s sh hub/installer/install.sh`
Expected: 无输出（退出码 0）。没装 shellcheck 时：`apt-get install -y shellcheck` 或 `brew install shellcheck`。

Run: `dash -n hub/installer/install.sh && busybox sh -n hub/installer/install.sh`
Expected: 无输出。（缺 `dash` 或 `busybox` 的机器跳过对应一半；CI 在 Task 18 中两者都跑。）

- [ ] **Step 6: 提交**

```bash
git add hub/installer
git commit -m "feat(installer): add the POSIX agent install script"
```

---

### Task 12: `install.ps1`

**Files:**
- Create: `hub/installer/install.ps1`
- Modify: `hub/installer/scripts.go`（追加一个 embed 变量）
- Test: `hub/installer/installps1_test.go`

**Interfaces:**
- Consumes: Task 11 的 `render(script, hubURL string) string`、`hexSum(b []byte) string`（测试辅助，定义在 `installsh_test.go`）。
- Produces:
  - `hub/installer/install.ps1`：模板，占位符 `@@HUB_URL@@`；参数 `-Hub`、`-Token`、`-EnrollToken`、`-Name`、`-GithubMirror`、`-NoService`、`-Uninstall`、`-DryRun`。
  - 包内变量 `installPs1 string`。
  - 与 `install.sh` 相同的分工（规格 7.7）：脚本把 `ovp-agent.exe` 下载到临时目录、校验，然后运行 `<tmp>\ovp-agent.exe install --hub … --token …|--enroll-token … [--name …] [--github-mirror …]`。复制到 `%ProgramFiles%\OmniViewPlus\agent\ovp-agent.exe`、给 LocalService 授权、停止旧服务并注册 `OmniViewPlusAgent` 服务都由 `ovp-agent install` 完成。
  - `-NoService` 时由脚本把文件放到 `%ProgramFiles%\OmniViewPlus\agent\`；`-Uninstall` 运行该目录下的 `ovp-agent.exe uninstall` 再删除残留文件。环境变量 `OVP_INSTALL_DIR` 可覆盖这个目录（仅影响 `-NoService` 与 `-Uninstall`），设置后不要求管理员权限，供测试使用。

脚本用 `return` 而不是 `exit` 结束，这样用 `& ([scriptblock]::Create(...))` 方式执行时不会关掉用户的 PowerShell 窗口；错误一律 `throw`（`-File` 方式运行时退出码为 1）。兼容 Windows PowerShell 5.1 与 PowerShell 7。

- [ ] **Step 1: 写失败的测试**

`hub/installer/installps1_test.go`：

```go
package installer

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Source of a stand-in ovp-agent.exe: logs its arguments, prints a version line.
const fakeAgentGo = `package main

import (
	"fmt"
	"os"
	"strings"
)

func main() {
	if p := os.Getenv("OVP_FAKE_LOG"); p != "" {
		f, _ := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		fmt.Fprintln(f, strings.Join(os.Args[1:], " "))
		f.Close()
	}
	fmt.Println("ovp-agent 9.9.9")
}
`

func findPowerShell(t *testing.T) string {
	t.Helper()
	for _, name := range []string{"powershell", "pwsh"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	t.Skip("PowerShell not found")
	return ""
}

func writePs1(t *testing.T, hubURL string) string {
	t.Helper()
	script := filepath.Join(t.TempDir(), "install.ps1")
	if err := os.WriteFile(script, []byte(render(installPs1, hubURL)), 0o644); err != nil {
		t.Fatal(err)
	}
	return script
}

// Runs on every OS that has PowerShell: the script must parse without errors.
func TestInstallPs1Parses(t *testing.T) {
	ps := findPowerShell(t)
	script := writePs1(t, "https://mon.example.com")
	check := `$errs = $null; [System.Management.Automation.Language.Parser]::ParseFile($args[0], [ref]$null, [ref]$errs) | Out-Null; ` +
		`if ($errs.Count -gt 0) { $errs | ForEach-Object { Write-Output $_.Message }; exit 1 }`
	out, err := exec.Command(ps, "-NoProfile", "-NonInteractive", "-Command", "& { "+check+" } '"+script+"'").CombinedOutput()
	if err != nil {
		t.Fatalf("install.ps1 has syntax errors: %v\n%s", err, out)
	}
}

type psRun struct {
	code       int
	out        string
	installDir string
	log        string
}

func runInstallPs1(t *testing.T, hubURL string, args ...string) psRun {
	t.Helper()
	if runtime.GOOS != "windows" {
		t.Skip("install.ps1 behaviour tests run on Windows only")
	}
	ps := findPowerShell(t)
	script := writePs1(t, hubURL)
	dir := t.TempDir()
	r := psRun{installDir: filepath.Join(dir, "agent")}
	logPath := filepath.Join(dir, "agent.log")
	full := append([]string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", script}, args...)
	cmd := exec.Command(ps, full...)
	cmd.Env = append(os.Environ(), "OVP_INSTALL_DIR="+r.installDir, "OVP_FAKE_LOG="+logPath)
	out, err := cmd.CombinedOutput()
	r.out = string(out)
	if ee, ok := err.(*exec.ExitError); ok {
		r.code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(logPath); err == nil {
		r.log = string(b)
	}
	return r
}

func buildFakeAgentExe(t *testing.T) []byte {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(fakeAgentGo), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "build", "-o", "fake.exe", "main.go")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GO111MODULE=off", "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build fake agent: %v\n%s", err, out)
	}
	b, err := os.ReadFile(filepath.Join(dir, "fake.exe"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func windowsArch() string {
	if runtime.GOARCH == "arm64" {
		return "arm64"
	}
	return "amd64"
}

func TestInstallPs1DryRun(t *testing.T) {
	r := runInstallPs1(t, "", "-Hub", "https://mon.example.com/", "-EnrollToken", "enr-secret", "-DryRun")
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	for _, want := range []string{"[dry-run]", "windows/" + windowsArch(), "https://mon.example.com/dl/SHA256SUMS"} {
		if !strings.Contains(r.out, want) {
			t.Errorf("dry-run output lacks %q:\n%s", want, r.out)
		}
	}
	if strings.Contains(r.out, "enr-secret") {
		t.Error("dry-run must not print the token")
	}
	if _, err := os.Stat(r.installDir); !os.IsNotExist(err) {
		t.Error("dry-run created the install directory")
	}
}

func TestInstallPs1FromHub(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("install.ps1 behaviour tests run on Windows only")
	}
	exe := buildFakeAgentExe(t)
	name := "ovp-agent_9.9.9_windows_" + windowsArch() + ".exe"
	sums := strings.Repeat("0", 64) + "  ovp-agent_9.9.8_windows_" + windowsArch() + ".exe\n" + hexSum(exe) + "  " + name + "\n"
	hub := fakeHub(t, map[string][]byte{"SHA256SUMS": []byte(sums), name: exe})

	r := runInstallPs1(t, hub.URL, "-Token", "tok-123", "-Name", "win-1")
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	// The script only downloads, verifies and calls "ovp-agent install" from
	// the temporary copy; copying the binary into place is the agent's job.
	if _, err := os.Stat(r.installDir); !os.IsNotExist(err) {
		t.Error("the script must not copy the binary itself when a service is registered")
	}
	want := "install --hub " + hub.URL + " --token tok-123 --name win-1"
	if !strings.Contains(r.log, want) {
		t.Errorf("agent was not asked to register the service.\nwant: %s\ngot:\n%s", want, r.log)
	}
}

func TestInstallPs1NoServiceThenUninstall(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("install.ps1 behaviour tests run on Windows only")
	}
	exe := buildFakeAgentExe(t)
	name := "ovp-agent_9.9.9_windows_" + windowsArch() + ".exe"
	hub := fakeHub(t, map[string][]byte{"SHA256SUMS": []byte(hexSum(exe) + "  " + name + "\n"), name: exe})

	r := runInstallPs1(t, hub.URL, "-NoService")
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	bin := filepath.Join(r.installDir, "ovp-agent.exe")
	if _, err := os.Stat(bin); err != nil {
		t.Fatalf("-NoService must place the binary itself: %v", err)
	}
	if strings.Contains(r.log, "install") {
		t.Errorf("-NoService must skip service registration, got: %s", r.log)
	}

	// Uninstall with the same install directory.
	ps := findPowerShell(t)
	logPath := filepath.Join(t.TempDir(), "agent.log")
	cmd := exec.Command(ps, "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", writePs1(t, hub.URL), "-Uninstall")
	cmd.Env = append(os.Environ(), "OVP_INSTALL_DIR="+r.installDir, "OVP_FAKE_LOG="+logPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("uninstall: %v\n%s", err, out)
	}
	if _, err := os.Stat(bin); !os.IsNotExist(err) {
		t.Error("binary still present after -Uninstall")
	}
	if b, _ := os.ReadFile(logPath); !strings.Contains(string(b), "uninstall") {
		t.Errorf("ovp-agent uninstall was not called: %q", b)
	}
}

func TestInstallPs1RejectsTamperedDownload(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("install.ps1 behaviour tests run on Windows only")
	}
	name := "ovp-agent_9.9.9_windows_" + windowsArch() + ".exe"
	hub := fakeHub(t, map[string][]byte{
		"SHA256SUMS": []byte(strings.Repeat("a", 64) + "  " + name + "\n"),
		name:         []byte("not the signed binary"),
	})
	r := runInstallPs1(t, hub.URL, "-Token", "tok-123")
	if r.code == 0 || !strings.Contains(r.out, "SHA-256 mismatch") {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if _, err := os.Stat(filepath.Join(r.installDir, "ovp-agent.exe")); !os.IsNotExist(err) {
		t.Fatal("a tampered binary must not be installed")
	}
}

func TestInstallPs1RequiresToken(t *testing.T) {
	r := runInstallPs1(t, "", "-Hub", "https://mon.example.com")
	if r.code == 0 || !strings.Contains(r.out, "-Token or -EnrollToken") {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
}
```

`fakeHub` 定义在 Task 11 的 `installsh_test.go` 中（同一个包），签名 `func fakeHub(t *testing.T, files map[string][]byte) *httptest.Server`，按 `/dl/<文件名>` 提供 `files`。

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./hub/installer/ -run InstallPs1`
Expected: 编译失败，`undefined: installPs1`。

- [ ] **Step 3: 写脚本**

`hub/installer/install.ps1`：

```powershell
#Requires -Version 5.1
<#
.SYNOPSIS
    OmniViewPlus agent installer for Windows.
.DESCRIPTION
    Downloads ovp-agent from the hub (falling back to GitHub Releases),
    verifies its SHA-256 and runs "ovp-agent install", which copies the
    binary to %ProgramFiles%\OmniViewPlus\agent and registers the
    OmniViewPlusAgent service.
.EXAMPLE
    & ([scriptblock]::Create((Invoke-WebRequest -UseBasicParsing https://mon.example.com/install.ps1).Content)) -Hub https://mon.example.com -Token <token>
.LINK
    https://github.com/tsix2019/omniviewplus
#>
[CmdletBinding()]
param(
    [string]$Hub = '',
    [string]$Token = '',
    [string]$EnrollToken = '',
    [string]$Name = '',
    [string]$GithubMirror = '',
    [switch]$NoService,
    [switch]$Uninstall,
    [switch]$DryRun
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

# Filled in by the hub when it serves this script; empty when run from a plain copy.
$HubDefault = '@@HUB_URL@@'
if ($HubDefault.StartsWith('@@')) { $HubDefault = '' }

$Repo = 'tsix2019/omniviewplus'
$ServiceName = 'OmniViewPlusAgent'
# Where -NoService puts the binary and where -Uninstall looks for it. When a
# service is registered, "ovp-agent install" copies itself into place instead.
if ($env:OVP_INSTALL_DIR) {
    $InstallDir = $env:OVP_INSTALL_DIR
} else {
    $InstallDir = Join-Path $env:ProgramFiles 'OmniViewPlus\agent'
}
$Bin = Join-Path $InstallDir 'ovp-agent.exe'

function Write-Log([string]$Message) {
    Write-Host "ovp-install: $Message"
}

function Get-Arch {
    switch ($env:PROCESSOR_ARCHITECTURE) {
        'AMD64' { return 'amd64' }
        'ARM64' { return 'arm64' }
        default { throw "unsupported architecture: $($env:PROCESSOR_ARCHITECTURE)" }
    }
}

function Test-Admin {
    $identity = [Security.Principal.WindowsIdentity]::GetCurrent()
    $principal = New-Object Security.Principal.WindowsPrincipal($identity)
    return $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
}

function Get-File([string]$Url, [string]$Dest) {
    Invoke-WebRequest -UseBasicParsing -Uri $Url -OutFile $Dest
}

# Returns the last "<hash>  <file>" line whose file name matches, i.e. the newest version.
function Select-SumLine([string]$SumsPath, [string]$FilePattern) {
    $pattern = '^[0-9a-f]{64}\s+' + $FilePattern + '$'
    $found = @(Get-Content -LiteralPath $SumsPath | Where-Object { $_ -match $pattern })
    if ($found.Count -eq 0) { return $null }
    $parts = $found[-1].Trim() -split '\s+', 2
    return [pscustomobject]@{ Hash = $parts[0].ToLowerInvariant(); File = $parts[1] }
}

function Assert-Hash([string]$Path, [string]$Want) {
    $got = (Get-FileHash -Algorithm SHA256 -LiteralPath $Path).Hash.ToLowerInvariant()
    if ($got -ne $Want) {
        throw "SHA-256 mismatch for $(Split-Path -Leaf $Path): want $Want, got $got"
    }
}

function Get-FromHub([string]$Tmp, [string]$Arch) {
    $sums = Join-Path $Tmp 'hub.sums'
    try { Get-File "$Hub/dl/SHA256SUMS" $sums } catch { return $false }
    $line = Select-SumLine $sums ('ovp-agent_[^\s/\\]+_windows_' + $Arch + '\.exe')
    if ($null -eq $line) { return $false }
    $dest = Join-Path $Tmp 'ovp-agent.exe'
    try { Get-File "$Hub/dl/$($line.File)" $dest } catch { return $false }
    Assert-Hash $dest $line.Hash
    Write-Log "downloaded $($line.File) from $Hub"
    return $true
}

function Get-FromGitHub([string]$Tmp, [string]$Arch, [string]$Base) {
    $sums = Join-Path $Tmp 'gh.sums'
    try { Get-File "$Base/SHA256SUMS" $sums } catch { return $false }
    $line = Select-SumLine $sums ('ovp-agent_[^\s/\\]+_windows_' + $Arch + '\.zip')
    if ($null -eq $line) { return $false }
    $zip = Join-Path $Tmp $line.File
    try { Get-File "$Base/$($line.File)" $zip } catch { return $false }
    Assert-Hash $zip $line.Hash
    $unpacked = Join-Path $Tmp 'x'
    Expand-Archive -LiteralPath $zip -DestinationPath $unpacked -Force
    $exe = Join-Path $unpacked 'ovp-agent.exe'
    if (-not (Test-Path -LiteralPath $exe)) { throw "$($line.File) does not contain ovp-agent.exe" }
    Move-Item -LiteralPath $exe -Destination (Join-Path $Tmp 'ovp-agent.exe') -Force
    Write-Log "downloaded $($line.File) from GitHub Releases"
    return $true
}

$Arch = Get-Arch
if (-not $Hub) { $Hub = $HubDefault }
$Hub = $Hub.TrimEnd('/')
Write-Log "system: windows/$Arch"

if ($Uninstall) {
    if ($DryRun) {
        Write-Log "[dry-run] $Bin uninstall"
        Write-Log "[dry-run] remove $Bin"
        return
    }
    if (Test-Path -LiteralPath $Bin) {
        & $Bin uninstall
        if ($LASTEXITCODE -ne 0) { Write-Log 'removing the service reported an error; continuing' }
    }
    Remove-Item -LiteralPath $Bin, "$Bin.bak" -Force -ErrorAction SilentlyContinue
    Write-Log 'ovp-agent removed'
    return
}

if (-not $Hub) { throw '-Hub is required' }
if ($Hub -notmatch '^https?://') { throw '-Hub must start with http:// or https://' }
if (-not $NoService -and -not $Token -and -not $EnrollToken) {
    throw 'one of -Token or -EnrollToken is required'
}

$GitHubBase = "https://github.com/$Repo/releases/latest/download"
if ($GithubMirror) { $GitHubBase = $GithubMirror.TrimEnd('/') + '/' + $GitHubBase }

if ($DryRun) {
    Write-Log "[dry-run] download $Hub/dl/SHA256SUMS and the newest ovp-agent for windows_$Arch"
    Write-Log "[dry-run] if the hub has none: $GitHubBase/"
    Write-Log '[dry-run] verify SHA-256'
    if ($NoService) {
        Write-Log "[dry-run] copy the binary to $Bin, skip service registration (-NoService)"
    } else {
        Write-Log "[dry-run] run the downloaded binary: ovp-agent.exe install --hub $Hub (token not shown), service: $ServiceName"
    }
    return
}

if (-not $env:OVP_INSTALL_DIR -and -not (Test-Admin)) {
    throw 'please run this script from an elevated (Administrator) PowerShell'
}

$Tmp = Join-Path ([IO.Path]::GetTempPath()) ('ovp-install-' + [Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $Tmp | Out-Null
try {
    if (-not (Get-FromHub $Tmp $Arch)) {
        Write-Log "the hub has no ovp-agent for windows_$Arch; trying GitHub Releases"
        if (-not (Get-FromGitHub $Tmp $Arch $GitHubBase)) {
            throw "could not download ovp-agent for windows_$Arch"
        }
    }

    $Downloaded = Join-Path $Tmp 'ovp-agent.exe'
    & $Downloaded version | Out-Null
    if ($LASTEXITCODE -ne 0) { throw "the downloaded binary does not run on this system (windows/$Arch)" }

    if ($NoService) {
        New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
        Copy-Item -LiteralPath $Downloaded -Destination $Bin -Force
        Write-Log "installed $Bin; skipping service registration (-NoService)"
    } else {
        # "ovp-agent install" copies the binary to its final location, grants
        # LocalService access to it and registers the service.
        $installArgs = @('install', '--hub', $Hub)
        if ($Token) { $installArgs += @('--token', $Token) }
        if ($EnrollToken) { $installArgs += @('--enroll-token', $EnrollToken) }
        if ($Name) { $installArgs += @('--name', $Name) }
        if ($GithubMirror) { $installArgs += @('--github-mirror', $GithubMirror.TrimEnd('/')) }
        & $Downloaded @installArgs
        if ($LASTEXITCODE -ne 0) { throw "ovp-agent install failed with exit code $LASTEXITCODE" }
        Write-Log "ovp-agent is registered as the $ServiceName service and will appear on the hub within 30 seconds"
    }
} finally {
    Remove-Item -LiteralPath $Tmp -Recurse -Force -ErrorAction SilentlyContinue
}
```

在 `hub/installer/scripts.go` 的 `installSh` 声明之后追加：

```go
//go:embed install.ps1
var installPs1 string
```

- [ ] **Step 4: 运行测试确认通过**

Run（Windows）: `go test ./hub/installer/ -v -run InstallPs1`
Expected: `TestInstallPs1Parses`、`TestInstallPs1DryRun`、`TestInstallPs1FromHub`、`TestInstallPs1NoServiceThenUninstall`、`TestInstallPs1RejectsTamperedDownload`、`TestInstallPs1RequiresToken` 全部 PASS。

Run（Linux/macOS）: 同一命令。Expected: 装有 `pwsh` 时 `TestInstallPs1Parses` PASS，其余 SKIP；没有 `pwsh` 时全部 SKIP。

- [ ] **Step 5: 提交**

```bash
git add hub/installer
git commit -m "feat(installer): add the Windows agent install script"
```

---

### Task 13: 安装脚本与下载端点的 HTTP 处理器

**Files:**
- Create: `hub/installer/handler.go`
- Test: `hub/installer/handler_test.go`

**Interfaces:**
- Consumes:
  - Task 11/12 的 `installSh`、`installPs1`、`render(script, hubURL string) string`
  - Task 7 的 `update.OpenRepo(root string) (*update.Repo, error)`、`(*update.Repo).Import(srcDir string) (int, error)`、`Get(name string) (update.AgentFile, bool)`、`Path(f update.AgentFile) string`、`Sums(minVersion string) []byte`、`update.ParseAgentFileName(name string) (version, goos, arch string, ok bool)`
  - `semver.Valid`、`semver.Compare`
  - `api.IsHTTPS(r *http.Request) bool`；测试里用 `api.NoteForwardedProto(r *http.Request, trusted []netip.Prefix) *http.Request`（规格 19.3）
- Produces:

```go
type Options struct {
    Repo      *update.Repo
    PublicURL string // config key public_url; may be empty
    Version   string // meta.Version; agents older than this are not served
}
func New(o Options) *Handler
// Register adds "GET /install.sh", "GET /install.ps1" and "GET /dl/{file}".
func (h *Handler) Register(mux *http.ServeMux)
```

行为：
- `/install.sh`、`/install.ps1`：把 `@@HUB_URL@@` 渲染为服务端地址——`public_url` 非空用它；否则用 `http(s)://<请求的 Host>`。协议用计划 4 导出的 `api.IsHTTPS(r *http.Request) bool` 判定（规格 19.3，按请求判断）：`r.TLS != nil` 为 `https`；或者这次请求的直连对端在 `trusted_proxies` 内且带 `X-Forwarded-Proto: https` 为 `https`——这个结论由根中间件 `realIP` 在改写 `RemoteAddr` 之前用 `api.NoteForwardedProto(r, trusted []netip.Prefix) *http.Request` 写进请求上下文，`IsHTTPS` 自己不读请求头；其余为 `http`。所以「配置了受信代理，但不受信的对端直连并伪造该头」得到 `http`。`X-Forwarded-Host` 一律不采信：反向代理改写了 `Host` 的部署需要设置 `public_url`。`hub/installer` 导入 `hub/api` 不构成导入环（`hub/api` 不导入 `hub/installer` 或 `hub/update`）。地址不符合严格的字符白名单时渲染为空串（脚本会要求显式 `--hub`），防止通过伪造 `Host` 头向脚本注入内容。响应带 `Cache-Control: no-store`。
- `/dl/{file}`：`file` 为 `SHA256SUMS` 时返回仓库里不低于服务端版本的文件清单；否则必须通过 `ParseAgentFileName` 白名单、版本不低于服务端版本、且在仓库索引中存在，才返回文件；其余一律 404。处理器从不把用户输入拼进文件路径。
- 这三个端点是公开的（安装时还没有凭据），不经过 `api.Server.Handle`。

- [ ] **Step 1: 写失败的测试**

`hub/installer/handler_test.go`：

```go
package installer

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/update"
)

func newMux(t *testing.T, publicURL, version string) *http.ServeMux {
	t.Helper()
	src := t.TempDir()
	for name, content := range map[string]string{
		"ovp-agent_0.1.0_linux_amd64":       "old-agent",
		"ovp-agent_0.2.0_linux_amd64":       "agent-linux",
		"ovp-agent_0.2.0_windows_amd64.exe": "agent-windows",
	} {
		os.WriteFile(filepath.Join(src, name), []byte(content), 0o755)
	}
	repo, err := update.OpenRepo(filepath.Join(t.TempDir(), "agents"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Import(src); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	New(Options{Repo: repo, PublicURL: publicURL, Version: version}).Register(mux)
	return mux
}

func get(mux *http.ServeMux, path, host string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if host != "" {
		req.Host = host
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestInstallScriptsUsePublicURL(t *testing.T) {
	mux := newMux(t, "https://mon.example.com/", "0.2.0")

	sh := get(mux, "/install.sh", "")
	if sh.Code != http.StatusOK {
		t.Fatalf("install.sh status = %d", sh.Code)
	}
	if !strings.Contains(sh.Body.String(), "HUB_DEFAULT='https://mon.example.com'") || strings.Contains(sh.Body.String(), "@@HUB_URL@@") {
		t.Error("install.sh was not rendered with the public URL")
	}
	if ct := sh.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/x-shellscript") {
		t.Errorf("install.sh Content-Type = %q", ct)
	}
	if cc := sh.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("install.sh Cache-Control = %q", cc)
	}

	ps := get(mux, "/install.ps1", "")
	if ps.Code != http.StatusOK || !strings.Contains(ps.Body.String(), "$HubDefault = 'https://mon.example.com'") {
		t.Errorf("install.ps1 was not rendered with the public URL (status %d)", ps.Code)
	}
}

func TestInstallScriptFallsBackToRequestHost(t *testing.T) {
	mux := newMux(t, "", "0.2.0")
	body := get(mux, "/install.sh", "hub.lan:4399").Body.String()
	if !strings.Contains(body, "HUB_DEFAULT='http://hub.lan:4399'") {
		t.Error("install.sh should use the request host when public_url is empty")
	}
}

// Spec 19.3: https when the request arrived over TLS, or when its direct peer
// is a trusted proxy that forwarded https. The root middleware records that
// with api.NoteForwardedProto before it rewrites RemoteAddr; the cases below
// do the same. X-Forwarded-Host is never used.
func TestHubURLScheme(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	const proxyPeer, otherPeer = "10.1.2.3:5555", "203.0.113.9:5555"
	for _, tc := range []struct {
		name      string
		publicURL string
		trusted   []netip.Prefix // nil: trusted_proxies is not configured
		peer      string         // direct peer (RemoteAddr before rewriting)
		tls       bool
		header    map[string]string
		want      string
	}{
		{name: "plain", peer: otherPeer, want: "http://hub.lan:4399"},
		{name: "direct TLS", peer: otherPeer, tls: true, want: "https://hub.lan:4399"},
		{name: "trusted proxy says https", trusted: trusted, peer: proxyPeer,
			header: map[string]string{"X-Forwarded-Proto": "https"}, want: "https://hub.lan:4399"},
		{name: "trusted proxy says http", trusted: trusted, peer: proxyPeer,
			header: map[string]string{"X-Forwarded-Proto": "http"}, want: "http://hub.lan:4399"},
		{name: "trusted proxy without header", trusted: trusted, peer: proxyPeer, want: "http://hub.lan:4399"},
		{name: "header without trusted_proxies", peer: proxyPeer,
			header: map[string]string{"X-Forwarded-Proto": "https"}, want: "http://hub.lan:4399"},
		{name: "trusted_proxies configured, untrusted direct peer forges the header", trusted: trusted, peer: otherPeer,
			header: map[string]string{"X-Forwarded-Proto": "https"}, want: "http://hub.lan:4399"},
		{name: "forwarded host ignored", trusted: trusted, peer: proxyPeer,
			header: map[string]string{"X-Forwarded-Proto": "https", "X-Forwarded-Host": "evil.example"}, want: "https://hub.lan:4399"},
		{name: "public_url wins", publicURL: "https://mon.example.com/", trusted: trusted, peer: proxyPeer,
			header: map[string]string{"X-Forwarded-Proto": "http"}, want: "https://mon.example.com"},
	} {
		h := New(Options{PublicURL: tc.publicURL, Version: "0.2.0"})
		req := httptest.NewRequest(http.MethodGet, "/install.sh", nil)
		req.Host = "hub.lan:4399"
		req.RemoteAddr = tc.peer
		if tc.tls {
			req.TLS = &tls.ConnectionState{}
		}
		for k, v := range tc.header {
			req.Header.Set(k, v)
		}
		req = api.NoteForwardedProto(req, tc.trusted)
		if got := h.hubURL(req); got != tc.want {
			t.Errorf("%s: hubURL = %q, want %q", tc.name, got, tc.want)
		}
	}

	// The handler must not read the header itself: without the middleware's
	// note, a forwarded-proto header changes nothing.
	req := httptest.NewRequest(http.MethodGet, "/install.sh", nil)
	req.Host = "hub.lan:4399"
	req.RemoteAddr = proxyPeer
	req.Header.Set("X-Forwarded-Proto", "https")
	if got := New(Options{Version: "0.2.0"}).hubURL(req); got != "http://hub.lan:4399" {
		t.Errorf("handler read X-Forwarded-Proto itself: hubURL = %q", got)
	}
}

func TestInstallScriptIgnoresHostileHostHeader(t *testing.T) {
	mux := newMux(t, "", "0.2.0")
	for _, host := range []string{"evil'; rm -rf / #", "a b", "x$(id)", "h`id`"} {
		body := get(mux, "/install.sh", host).Body.String()
		if !strings.Contains(body, "HUB_DEFAULT=''") {
			t.Errorf("host %q leaked into the script", host)
		}
	}
}

func TestDownloadServesWhitelistedAgentFiles(t *testing.T) {
	mux := newMux(t, "", "0.2.0")

	ok := get(mux, "/dl/ovp-agent_0.2.0_linux_amd64", "")
	if ok.Code != http.StatusOK || ok.Body.String() != "agent-linux" {
		t.Fatalf("status = %d, body = %q", ok.Code, ok.Body.String())
	}
	if ct := ok.Header().Get("Content-Type"); ct != "application/octet-stream" {
		t.Errorf("Content-Type = %q", ct)
	}

	sums := get(mux, "/dl/SHA256SUMS", "")
	if sums.Code != http.StatusOK {
		t.Fatalf("SHA256SUMS status = %d", sums.Code)
	}
	listing := sums.Body.String()
	if !strings.Contains(listing, "  ovp-agent_0.2.0_linux_amd64\n") || !strings.Contains(listing, "  ovp-agent_0.2.0_windows_amd64.exe\n") {
		t.Errorf("SHA256SUMS incomplete:\n%s", listing)
	}
	if strings.Contains(listing, "0.1.0") {
		t.Errorf("SHA256SUMS lists an agent older than the hub:\n%s", listing)
	}
}

func TestDownloadRejectsEverythingElse(t *testing.T) {
	mux := newMux(t, "", "0.2.0")
	for _, path := range []string{
		"/dl/ovp-agent_0.1.0_linux_amd64", // exists, but older than the hub
		"/dl/ovp-agent_0.2.0_linux_arm64", // valid name, not in the repository
		"/dl/master.key",
		"/dl/config.yaml",
		"/dl/SHA256SUMS.sig",
		"/dl/",
	} {
		if rec := get(mux, path, ""); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", path, rec.Code)
		}
	}
	for _, path := range []string{"/dl/..%2Fmaster.key", "/dl/%2e%2e/master.key", "/dl/0.2.0/ovp-agent_0.2.0_linux_amd64"} {
		if rec := get(mux, path, ""); rec.Code == http.StatusOK {
			t.Errorf("GET %s = 200, traversal must never succeed", path)
		}
	}
}

func TestDevelopmentBuildServesAllVersions(t *testing.T) {
	mux := newMux(t, "", "dev")
	if rec := get(mux, "/dl/ovp-agent_0.1.0_linux_amd64", ""); rec.Code != http.StatusOK {
		t.Errorf("dev hub should serve every bundled agent, got %d", rec.Code)
	}
}

func TestInstallerRoutesAreGetOnly(t *testing.T) {
	mux := newMux(t, "", "0.2.0")
	req := httptest.NewRequest(http.MethodPost, "/install.sh", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST /install.sh = %d, want 405", rec.Code)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./hub/installer/ -run "TestInstallScript|TestDownload|TestDevelopment|TestInstallerRoutes"`
Expected: 编译失败，`undefined: New`、`undefined: Options`。

- [ ] **Step 3: 写实现**

`hub/installer/handler.go`：

```go
package installer

import (
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/update"
	"github.com/tsix2019/omniviewplus/internal/semver"
)

type Options struct {
	Repo      *update.Repo
	PublicURL string // config key public_url; may be empty
	Version   string // meta.Version; agents older than this are not served
}

type Handler struct {
	repo      *update.Repo
	publicURL string
	min       string
}

func New(o Options) *Handler {
	min := o.Version
	if !semver.Valid(min) {
		min = "0.0.0" // development builds serve every bundled agent
	}
	return &Handler{repo: o.Repo, publicURL: strings.TrimRight(o.PublicURL, "/"), min: min}
}

// Register adds the public installer routes to mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /install.sh", h.script(installSh, "text/x-shellscript; charset=utf-8"))
	mux.HandleFunc("GET /install.ps1", h.script(installPs1, "text/plain; charset=utf-8"))
	mux.HandleFunc("GET /dl/{file}", h.download)
}

// Only addresses made of these characters are ever written into a script.
var hubURLRe = regexp.MustCompile(`^https?://[A-Za-z0-9.\-:\[\]]+(/[A-Za-z0-9._~/\-]*)?$`)

func (h *Handler) hubURL(r *http.Request) string {
	u := h.publicURL
	if u == "" {
		scheme := "http"
		// Per request: TLS, or a trusted direct peer forwarded https. The root
		// middleware recorded that with api.NoteForwardedProto (spec 19.3).
		if api.IsHTTPS(r) {
			scheme = "https"
		}
		// r.Host only: X-Forwarded-Host is never trusted.
		u = scheme + "://" + r.Host
	}
	if !hubURLRe.MatchString(u) {
		return ""
	}
	return u
}

func (h *Handler) script(tmpl, contentType string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Write([]byte(render(tmpl, h.hubURL(r))))
	}
}

func (h *Handler) download(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if name == "SHA256SUMS" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(h.repo.Sums(h.min))
		return
	}
	version, _, _, ok := update.ParseAgentFileName(name)
	if !ok || semver.Compare(version, h.min) < 0 {
		http.NotFound(w, r)
		return
	}
	file, ok := h.repo.Get(name)
	if !ok {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(h.repo.Path(file))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeContent(w, r, "", time.Time{}, f)
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./hub/installer/`
Expected: `ok  github.com/tsix2019/omniviewplus/hub/installer`（脚本行为测试按平台 PASS 或 SKIP）。

- [ ] **Step 5: 提交**

```bash
git add hub/installer
git commit -m "feat(installer): serve install scripts and whitelisted agent downloads"
```

---

### Task 14: `update` 子命令的共用流程（`internal/updatecmd`）

**Files:**
- Create: `internal/updatecmd/updatecmd.go`
- Test: `internal/updatecmd/updatecmd_test.go`

**Interfaces:**
- Consumes:
  - `(*ghrelease.Client).Latest(ctx) (*ghrelease.Release, error)`、`(*ghrelease.Client).Download(ctx, rel, asset, dst string) error`、`ghrelease.ArchName`、`ghrelease.ArchiveName`、`ghrelease.BinaryName`、`ghrelease.Extract`
  - `semver.Valid`、`semver.Compare`
  - `installtype.Docker`、`installtype.Package`
  - 测试用 `ghtest`
- Produces:

```go
type Options struct {
    Binary      string            // "ovp-hub" or "ovp-agent"
    Current     string            // meta.Version
    CheckOnly   bool              // --check
    Enabled     bool              // OVP_UPDATE_CHECK
    InstallType string            // installtype.Detect()
    GitHub      *ghrelease.Client
    ExePath     string            // resolved path of the running executable
    GOOS        string            // runtime.GOOS
    GOARCH      string            // runtime.GOARCH
    Out         io.Writer
    Replace     func(newPath, wantVersion string) error // selfupdate.Replace
}
func Run(ctx context.Context, o Options) int   // process exit code: 0 ok, 1 failure
func EnabledFromEnv(v string) bool             // "" and unparsable values mean true
```

流程（规格第 13 节）：检查 → 打印当前与最新版本 → 已是最新则结束 → `--check` 只提示 → 受管安装（Docker、包）只打印升级指引 → 下载对应系统和架构的压缩包（验签、校验）→ 解包 → 服务端额外把包内 `agents/` 下的文件复制到可执行文件旁的 `agents/` 目录 → `Replace`（试运行新文件、旧文件改名 `.bak`、新文件原子就位）。命令本身不重启服务，只提示用户重启；新进程启动后由既有流程确认或回滚（采集端见规格 7.8，服务端见 Task 15 的 `Settle`）。开发版（版本号不是语义化版本）可以 `--check`，但拒绝自替换。

- [ ] **Step 1: 写失败的测试**

`internal/updatecmd/updatecmd_test.go`：

```go
package updatecmd

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/ghrelease/ghtest"
)

const repo = "tsix2019/omniviewplus"

type env struct {
	gh       *ghtest.Server
	opts     Options
	out      *bytes.Buffer
	exeDir   string
	replaced []string // "<version>:<content of the new binary>" per Replace call
}

// newEnv publishes release 0.2.0 with a hub archive (linux/armv7) and an
// agent archive (windows/amd64), and prepares options for a hub at `current`.
func newEnv(t *testing.T, current string) *env {
	t.Helper()
	e := &env{gh: ghtest.New(t, repo), out: &bytes.Buffer{}, exeDir: t.TempDir()}
	e.gh.Publish("0.2.0", map[string][]byte{
		"ovp-hub_0.2.0_linux_armv7.tar.gz": ghtest.TarGz(map[string][]byte{
			"ovp-hub":                            []byte("new-hub"),
			"agents/ovp-agent_0.2.0_linux_amd64": []byte("bundled-agent"),
			"LICENSE":                            []byte("license"),
		}),
		"ovp-agent_0.2.0_windows_amd64.zip": ghtest.Zip(map[string][]byte{"ovp-agent.exe": []byte("new-agent")}),
	})
	exe := filepath.Join(e.exeDir, "ovp-hub")
	os.WriteFile(exe, []byte("old-hub"), 0o755)
	e.opts = Options{
		Binary: "ovp-hub", Current: current, Enabled: true, InstallType: "binary",
		GitHub:  &ghrelease.Client{Repo: repo, HTTP: e.gh.Client()},
		ExePath: exe, GOOS: "linux", GOARCH: "arm", Out: e.out,
		Replace: func(newPath, wantVersion string) error {
			b, err := os.ReadFile(newPath)
			if err != nil {
				return err
			}
			e.replaced = append(e.replaced, wantVersion+":"+string(b))
			return nil
		},
	}
	return e
}

func (e *env) run() int { return Run(context.Background(), e.opts) }

func (e *env) wantOutput(t *testing.T, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(e.out.String(), p) {
			t.Errorf("output lacks %q:\n%s", p, e.out.String())
		}
	}
}

func TestDisabledSendsNothing(t *testing.T) {
	e := newEnv(t, "0.1.0")
	e.opts.Enabled = false
	if code := e.run(); code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	e.wantOutput(t, "OVP_UPDATE_CHECK")
	if n := len(e.gh.Requests()); n != 0 {
		t.Errorf("%d requests sent while disabled", n)
	}
}

func TestUpToDate(t *testing.T) {
	e := newEnv(t, "0.2.0")
	if code := e.run(); code != 0 {
		t.Errorf("exit %d, want 0", code)
	}
	e.wantOutput(t, "Current version: 0.2.0", "Latest version:  0.2.0", "ovp-hub is up to date")
	if len(e.replaced) != 0 {
		t.Error("nothing should be replaced")
	}
}

func TestCheckOnly(t *testing.T) {
	e := newEnv(t, "0.1.0")
	e.opts.CheckOnly = true
	if code := e.run(); code != 0 {
		t.Errorf("exit %d, want 0", code)
	}
	e.wantOutput(t, "Latest version:  0.2.0", "https://github.com/tsix2019/omniviewplus/releases/tag/v0.2.0", "ovp-hub update")
	if n := len(e.gh.Requests()); n != 1 {
		t.Errorf("--check made %d requests, want exactly 1", n)
	}
	if len(e.replaced) != 0 {
		t.Error("--check must not replace anything")
	}
}

func TestManagedInstallsOnlyPrintGuidance(t *testing.T) {
	for typ, want := range map[string]string{
		"docker":  "docker pull ghcr.io/tsix2019/omniviewplus-hub:0.2.0",
		"package": "package manager",
	} {
		e := newEnv(t, "0.1.0")
		e.opts.InstallType = typ
		if code := e.run(); code != 0 {
			t.Errorf("%s: exit %d, want 0", typ, code)
		}
		e.wantOutput(t, "Latest version:  0.2.0", want)
		if len(e.replaced) != 0 || len(e.gh.Requests()) != 1 {
			t.Errorf("%s: a managed install must not download or replace anything", typ)
		}
	}
}

func TestHubUpdateReplacesBinaryAndBundledAgents(t *testing.T) {
	e := newEnv(t, "0.1.0")
	if code := e.run(); code != 0 {
		t.Fatalf("exit %d\n%s", code, e.out.String())
	}
	if len(e.replaced) != 1 || e.replaced[0] != "0.2.0:new-hub" {
		t.Fatalf("Replace calls = %v", e.replaced)
	}
	b, err := os.ReadFile(filepath.Join(e.exeDir, "agents", "ovp-agent_0.2.0_linux_amd64"))
	if err != nil || string(b) != "bundled-agent" {
		t.Errorf("bundled agent not installed next to the executable: %q, %v", b, err)
	}
	e.wantOutput(t, "Updated ovp-hub 0.1.0 -> 0.2.0", "Restart")
	entries, _ := os.ReadDir(e.exeDir)
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".ovp-update-") {
			t.Errorf("temporary directory %s left behind", entry.Name())
		}
	}
}

func TestAgentUpdateOnWindowsUsesZip(t *testing.T) {
	e := newEnv(t, "0.1.0")
	e.opts.Binary, e.opts.GOOS, e.opts.GOARCH = "ovp-agent", "windows", "amd64"
	e.opts.ExePath = filepath.Join(e.exeDir, "ovp-agent.exe")
	if code := e.run(); code != 0 {
		t.Fatalf("exit %d\n%s", code, e.out.String())
	}
	if len(e.replaced) != 1 || e.replaced[0] != "0.2.0:new-agent" {
		t.Fatalf("Replace calls = %v", e.replaced)
	}
	if _, err := os.Stat(filepath.Join(e.exeDir, "agents")); !os.IsNotExist(err) {
		t.Error("the agent has no bundled agents directory")
	}
}

func TestTamperedReleaseIsRejected(t *testing.T) {
	e := newEnv(t, "0.1.0")
	e.gh.Replace("ovp-hub_0.2.0_linux_armv7.tar.gz", ghtest.TarGz(map[string][]byte{
		"ovp-hub":                            []byte("evil-hub"),
		"agents/ovp-agent_0.2.0_linux_amd64": []byte("evil-agent"),
	}))
	if code := e.run(); code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	e.wantOutput(t, "Update failed")
	if len(e.replaced) != 0 {
		t.Error("a tampered release must never replace the binary")
	}
	if _, err := os.Stat(filepath.Join(e.exeDir, "agents")); !os.IsNotExist(err) {
		t.Error("files from a tampered release must not be installed")
	}
}

func TestGitHubUnreachable(t *testing.T) {
	e := newEnv(t, "0.1.0")
	e.gh.SetAPIStatus(http.StatusServiceUnavailable)
	if code := e.run(); code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	e.wantOutput(t, "Could not check for updates")
}

func TestDevelopmentBuild(t *testing.T) {
	e := newEnv(t, "dev")
	e.opts.CheckOnly = true
	if code := e.run(); code != 0 {
		t.Errorf("--check on a dev build: exit %d, want 0", code)
	}
	e.wantOutput(t, "Latest version:  0.2.0")

	e = newEnv(t, "dev")
	if code := e.run(); code != 1 {
		t.Errorf("update on a dev build: exit %d, want 1", code)
	}
	e.wantOutput(t, "development build")
	if len(e.replaced) != 0 {
		t.Error("a development build must not replace itself")
	}
}

func TestReplaceFailureIsReported(t *testing.T) {
	e := newEnv(t, "0.1.0")
	e.opts.Replace = func(string, string) error { return errors.New("new binary did not report version 0.2.0") }
	if code := e.run(); code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	e.wantOutput(t, "Update failed", "did not report version")
}

func TestEnabledFromEnv(t *testing.T) {
	for in, want := range map[string]bool{"": true, "true": true, "1": true, "false": false, "0": false, "FALSE": false, "maybe": true} {
		if got := EnabledFromEnv(in); got != want {
			t.Errorf("EnabledFromEnv(%q) = %v, want %v", in, got, want)
		}
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/updatecmd/`
Expected: 编译失败，`undefined: Options`、`undefined: Run`、`undefined: EnabledFromEnv`。

- [ ] **Step 3: 写实现**

`internal/updatecmd/updatecmd.go`：

```go
// Package updatecmd implements "ovp-hub update" and "ovp-agent update".
package updatecmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/installtype"
	"github.com/tsix2019/omniviewplus/internal/semver"
)

type Options struct {
	Binary      string // "ovp-hub" or "ovp-agent"
	Current     string // meta.Version
	CheckOnly   bool   // --check
	Enabled     bool   // OVP_UPDATE_CHECK
	InstallType string // installtype.Detect()
	GitHub      *ghrelease.Client
	ExePath     string // resolved path of the running executable
	GOOS        string // runtime.GOOS
	GOARCH      string // runtime.GOARCH
	Out         io.Writer
	Replace     func(newPath, wantVersion string) error // selfupdate.Replace
}

// EnabledFromEnv interprets OVP_UPDATE_CHECK; unset or unparsable means true.
func EnabledFromEnv(v string) bool {
	b, err := strconv.ParseBool(strings.TrimSpace(v))
	return err != nil || b
}

// Run checks GitHub for a newer release and, unless told otherwise, replaces
// the running executable with it. It returns the process exit code.
func Run(ctx context.Context, o Options) int {
	if !o.Enabled {
		fmt.Fprintln(o.Out, "Update checks are disabled (OVP_UPDATE_CHECK=false); nothing was sent.")
		return 1
	}
	rel, err := o.GitHub.Latest(ctx)
	if err != nil {
		fmt.Fprintf(o.Out, "Could not check for updates: %v\n", err)
		return 1
	}
	fmt.Fprintf(o.Out, "Current version: %s\n", o.Current)
	fmt.Fprintf(o.Out, "Latest version:  %s\n", rel.Version)

	released := semver.Valid(o.Current)
	if released && semver.Compare(rel.Version, o.Current) <= 0 {
		fmt.Fprintf(o.Out, "%s is up to date.\n", o.Binary)
		return 0
	}
	fmt.Fprintf(o.Out, "Release notes:   %s\n", rel.NotesURL)

	switch {
	case o.CheckOnly && !released:
		return 0
	case o.CheckOnly:
		fmt.Fprintf(o.Out, "Run `%s update` to upgrade.\n", o.Binary)
		return 0
	case !released:
		fmt.Fprintf(o.Out, "This is a development build (%s); it does not replace itself.\n", o.Current)
		return 1
	case o.InstallType == installtype.Docker:
		image := "ghcr.io/" + o.GitHub.Repo + "-" + strings.TrimPrefix(o.Binary, "ovp-")
		fmt.Fprintf(o.Out, "This is a Docker install. Upgrade with:\n  docker pull %s:%s\nthen recreate the container.\n", image, rel.Version)
		return 0
	case o.InstallType == installtype.Package:
		fmt.Fprintf(o.Out, "This %s was installed by a package manager. Upgrade it with that package manager.\n", o.Binary)
		return 0
	}

	if err := install(ctx, o, rel); err != nil {
		fmt.Fprintf(o.Out, "Update failed: %v\n", err)
		return 1
	}
	fmt.Fprintf(o.Out, "Updated %s %s -> %s.\n", o.Binary, o.Current, rel.Version)
	fmt.Fprintln(o.Out, "Restart the service to run the new version. The previous binary is kept as a .bak file and is restored automatically if the new one fails to start.")
	return 0
}

func install(ctx context.Context, o Options, rel *ghrelease.Release) error {
	exeDir := filepath.Dir(o.ExePath)
	// Work next to the executable so the final rename stays on one filesystem.
	tmp, err := os.MkdirTemp(exeDir, ".ovp-update-*")
	if err != nil {
		return fmt.Errorf("cannot write to %s (run as a user that may modify the installation): %w", exeDir, err)
	}
	defer os.RemoveAll(tmp)

	asset := ghrelease.ArchiveName(o.Binary, rel.Version, o.GOOS, ghrelease.ArchName(o.GOARCH))
	archive := filepath.Join(tmp, asset)
	if err := o.GitHub.Download(ctx, rel, asset, archive); err != nil {
		return err
	}
	unpacked := filepath.Join(tmp, "x")
	names, err := ghrelease.Extract(archive, unpacked)
	if err != nil {
		return err
	}
	newBin := filepath.Join(unpacked, ghrelease.BinaryName(o.Binary, o.GOOS))
	if _, err := os.Stat(newBin); err != nil {
		return fmt.Errorf("%s does not contain %s", asset, filepath.Base(newBin))
	}
	if err := os.Chmod(newBin, 0o755); err != nil {
		return err
	}

	// The hub archive bundles agent binaries; keep them next to the executable
	// so the new hub imports them on its next start.
	for _, name := range names {
		if path.Dir(name) != "agents" {
			continue
		}
		dst := filepath.Join(exeDir, "agents", path.Base(name))
		if err := copyFile(filepath.Join(unpacked, filepath.FromSlash(name)), dst); err != nil {
			return err
		}
	}
	return o.Replace(newBin, rel.Version)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	return errors.Join(copyErr, out.Close())
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/updatecmd/`
Expected: `ok  github.com/tsix2019/omniviewplus/internal/updatecmd`。

- [ ] **Step 5: 提交**

```bash
git add internal/updatecmd
git commit -m "feat(updatecmd): shared self-update flow for ovp-hub and ovp-agent"
```

---

### Task 15: 接入 `ovp-hub` 与 `ovp-agent`

**Files:**
- Create: `hub/update/startup.go`
- Test: `hub/update/startup_test.go`
- Create: `hub/cmd/ovp-hub/update.go`
- Test: `hub/cmd/ovp-hub/update_test.go`
- Create: `agent/cmd/ovp-agent/update.go`
- Test: `agent/cmd/ovp-agent/update_test.go`
- Modify: `hub/cmd/ovp-hub` 中带 `// cmd:extend` 标记的文件（命令表加一项）与带 `// wire:update` 标记的文件（`serve` 装配加一段）
- Modify: `agent/cmd/ovp-agent` 中定义 `func table() []command` 的文件（命令表加一项）

**Interfaces:**
- Consumes:
  - Task 14 的 `updatecmd.Run(ctx, updatecmd.Options) int`、`updatecmd.EnabledFromEnv(v string) bool`
  - Task 6 的 `installtype.Detect() string`
  - Task 7 的 `update.OpenRepo`、`(*update.Repo).Import`
  - Task 8/10 的 `update.New(update.Options) *update.Service`、`(*update.Service).Run(ctx)`、`(*update.Service).RegisterRoutes(srv *api.Server)`
  - Task 13 的 `installer.New(installer.Options) *installer.Handler`、`(*installer.Handler).Register(mux *http.ServeMux)`
  - `selfupdate.Replace`、`selfupdate.Pending`、`selfupdate.Confirm`、`selfupdate.Rollback`、`selfupdate.ExitRolledBack`
  - `meta.Version`、`meta.Repo`
- Produces:
  - `hub/update`：

```go
// SelfUpdate is the part of internal/selfupdate that Settle needs.
type SelfUpdate struct {
    Pending  func() bool
    Confirm  func() error
    Rollback func() error
}
// Settle finishes a pending self-update of the hub. Call it exactly once:
// with nil when the HTTP listener is up, or with the error that stopped the
// hub from starting. It returns the exit code the process must exit with,
// or 0 when the process should carry on.
func Settle(u SelfUpdate, startErr error, log *slog.Logger) int
```

  - `hub/cmd/ovp-hub`：`func runUpdate(ctx context.Context, args []string, stdout, stderr io.Writer) int`，与规格 19.2 的 `command{name, summary, run}` 形状一致，在 `// cmd:extend` 处登记。
  - `agent/cmd/ovp-agent`：`func runUpdate(args []string) int`，在 `func table() []command` 里登记为 `{"update", "...", runUpdate}`。
  - 命令行：`ovp-hub update [--check] [配置参数…]`、`ovp-agent update [--check] [--github-mirror URL]`。

另外消费规格 19.2 的 `config.Load(args []string, getenv func(string) string) (*Config, []string, error)`、字段 `Config.DataDir`、`PublicURL`、`Listen`、`Update.Check`、`Update.GithubMirror`，装配成员 `a.cfg`、`a.clk`、`a.log`、`a.st`、`a.ing`、`a.mux`、`a.background(fn func(ctx))`，以及 `selfupdate.Executable() (string, error)`。

`ovp-hub update` 用 `config.Load` 读取与 `serve` 完全相同的配置（配置文件、`OVP_` 环境变量、命令行参数，例如 `--config`、`--update-github-mirror`），所以配置文件里关掉检查更新时它同样拒绝执行。`ovp-agent update` 只读环境变量和自己的两个参数（`OVP_UPDATE_CHECK`、`OVP_GITHUB_MIRROR`、`OVP_INSTALL_TYPE`）：采集端配置加载函数的签名不在第 19 节里。见文末「规格澄清」。

- [ ] **Step 1: 写 `Settle` 的失败测试**

`hub/update/startup_test.go`：

```go
package update

import (
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/tsix2019/omniviewplus/internal/selfupdate"
)

type fakeSelfUpdate struct {
	pending              bool
	confirmed, rolledBack int
	rollbackErr          error
}

func (f *fakeSelfUpdate) ops() SelfUpdate {
	return SelfUpdate{
		Pending:  func() bool { return f.pending },
		Confirm:  func() error { f.confirmed++; return nil },
		Rollback: func() error { f.rolledBack++; return f.rollbackErr },
	}
}

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func TestSettle(t *testing.T) {
	startErr := errors.New("listen tcp :4399: bind: address already in use")

	f := &fakeSelfUpdate{pending: false}
	if code := Settle(f.ops(), startErr, quiet); code != 0 || f.confirmed+f.rolledBack != 0 {
		t.Errorf("nothing pending: code %d, %+v", code, f)
	}

	f = &fakeSelfUpdate{pending: true}
	if code := Settle(f.ops(), nil, quiet); code != 0 || f.confirmed != 1 || f.rolledBack != 0 {
		t.Errorf("started fine: code %d, %+v", code, f)
	}

	f = &fakeSelfUpdate{pending: true}
	if code := Settle(f.ops(), startErr, quiet); code != selfupdate.ExitRolledBack || f.rolledBack != 1 || f.confirmed != 0 {
		t.Errorf("failed to start: code %d, %+v", code, f)
	}

	f = &fakeSelfUpdate{pending: true, rollbackErr: errors.New("rename failed")}
	if code := Settle(f.ops(), startErr, quiet); code != 1 {
		t.Errorf("rollback failed: code %d, want 1", code)
	}
}
```

Run: `go test ./hub/update/ -run TestSettle`
Expected: 编译失败，`undefined: Settle`、`undefined: SelfUpdate`。

- [ ] **Step 2: 实现 `Settle`**

`hub/update/startup.go`：

```go
package update

import (
	"log/slog"

	"github.com/tsix2019/omniviewplus/internal/selfupdate"
)

// SelfUpdate is the part of internal/selfupdate that Settle needs.
type SelfUpdate struct {
	Pending  func() bool
	Confirm  func() error
	Rollback func() error
}

// Settle finishes a pending self-update of the hub. Call it exactly once:
// with nil when the HTTP listener is up, or with the error that stopped the
// hub from starting. It returns the exit code the process must exit with,
// or 0 when the process should carry on.
func Settle(u SelfUpdate, startErr error, log *slog.Logger) int {
	if !u.Pending() {
		return 0
	}
	if startErr == nil {
		if err := u.Confirm(); err != nil {
			log.Warn("could not remove the previous binary after a successful update", "error", err)
		} else {
			log.Info("self-update confirmed")
		}
		return 0
	}
	if err := u.Rollback(); err != nil {
		log.Error("the updated hub failed to start and the previous binary could not be restored", "start_error", startErr, "error", err)
		return 1
	}
	log.Error("the updated hub failed to start; the previous binary was restored", "start_error", startErr)
	return selfupdate.ExitRolledBack
}
```

Run: `go test ./hub/update/ -run TestSettle`
Expected: PASS。

- [ ] **Step 3: 写 `runUpdate` 的失败测试**

`hub/cmd/ovp-hub/update_test.go`：

```go
package main

import (
	"context"
	"io"
	"testing"
)

// With update checks disabled the command must stop before any network use.
func TestRunUpdateDisabled(t *testing.T) {
	t.Setenv("OVP_UPDATE_CHECK", "false")
	t.Setenv("OVP_DATA_DIR", t.TempDir())
	if code := runUpdate(context.Background(), []string{"--check"}, io.Discard, io.Discard); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
}

func TestRunUpdateRejectsUnknownFlag(t *testing.T) {
	t.Setenv("OVP_UPDATE_CHECK", "false")
	t.Setenv("OVP_DATA_DIR", t.TempDir())
	if code := runUpdate(context.Background(), []string{"--frobnicate"}, io.Discard, io.Discard); code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
}
```

`agent/cmd/ovp-agent/update_test.go`（采集端的 `runUpdate` 只接收参数）：

```go
package main

import "testing"

// With update checks disabled the command must stop before any network use.
func TestRunUpdateDisabled(t *testing.T) {
	t.Setenv("OVP_UPDATE_CHECK", "false")
	if code := runUpdate([]string{"--check"}); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
}

func TestRunUpdateRejectsUnknownFlag(t *testing.T) {
	t.Setenv("OVP_UPDATE_CHECK", "false")
	if code := runUpdate([]string{"--frobnicate"}); code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
}
```

Run: `go test -tags nowebui ./hub/cmd/ovp-hub/ ./agent/cmd/ovp-agent/ -run TestRunUpdate`
Expected: 编译失败，`undefined: runUpdate`。

- [ ] **Step 4: 实现两个 `runUpdate`**

`hub/cmd/ovp-hub/update.go`：

```go
package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"time"

	"github.com/tsix2019/omniviewplus/hub/config"
	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/installtype"
	"github.com/tsix2019/omniviewplus/internal/selfupdate"
	"github.com/tsix2019/omniviewplus/internal/updatecmd"
	"github.com/tsix2019/omniviewplus/proto/meta"
)

// runUpdate implements "ovp-hub update [--check]". Everything except --check
// is handed to config.Load, so the command sees the same configuration as
// "ovp-hub serve" (config file, OVP_* variables, --config and friends).
func runUpdate(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	check := false
	rest := make([]string, 0, len(args))
	for _, a := range args {
		if a == "--check" || a == "-check" {
			check = true
			continue
		}
		rest = append(rest, a)
	}
	cfg, extra, err := config.Load(rest, os.Getenv)
	if err != nil {
		fmt.Fprintln(stderr, "ovp-hub update:", err)
		return 2
	}
	if len(extra) > 0 {
		fmt.Fprintf(stderr, "ovp-hub update: unexpected argument %q\n", extra[0])
		return 2
	}
	// selfupdate.Executable resolves the /usr/local/bin symlink to the real
	// file in /opt/ovp-hub, which is the one that must be replaced.
	exe, err := selfupdate.Executable()
	if err != nil {
		fmt.Fprintln(stderr, "ovp-hub update: cannot locate the running executable:", err)
		return 1
	}
	return updatecmd.Run(ctx, updatecmd.Options{
		Binary:      "ovp-hub",
		Current:     meta.Version,
		CheckOnly:   check,
		Enabled:     cfg.Update.Check,
		InstallType: installtype.Detect(),
		GitHub:      &ghrelease.Client{Repo: meta.Repo, Mirror: cfg.Update.GithubMirror, HTTP: &http.Client{Timeout: 15 * time.Minute}},
		ExePath:     exe,
		GOOS:        runtime.GOOS,
		GOARCH:      runtime.GOARCH,
		Out:         stdout,
		Replace:     selfupdate.Replace,
	})
}
```

`agent/cmd/ovp-agent/update.go`：

```go
package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"runtime"
	"time"

	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/installtype"
	"github.com/tsix2019/omniviewplus/internal/selfupdate"
	"github.com/tsix2019/omniviewplus/internal/updatecmd"
	"github.com/tsix2019/omniviewplus/proto/meta"
)

// runUpdate implements "ovp-agent update [--check] [--github-mirror URL]".
func runUpdate(args []string) int {
	fs := flag.NewFlagSet("ovp-agent update", flag.ContinueOnError)
	check := fs.Bool("check", false, "only check whether a newer release exists")
	mirror := fs.String("github-mirror", os.Getenv("OVP_GITHUB_MIRROR"), "prefix for GitHub download URLs")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	// selfupdate.Executable resolves the /usr/local/bin symlink to the real
	// file in /opt/ovp-agent, which is the one that must be replaced.
	exe, err := selfupdate.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, "ovp-agent: cannot locate the running executable:", err)
		return 1
	}
	return updatecmd.Run(context.Background(), updatecmd.Options{
		Binary:      "ovp-agent",
		Current:     meta.Version,
		CheckOnly:   *check,
		Enabled:     updatecmd.EnabledFromEnv(os.Getenv("OVP_UPDATE_CHECK")),
		InstallType: installtype.Detect(),
		GitHub:      &ghrelease.Client{Repo: meta.Repo, Mirror: *mirror, HTTP: &http.Client{Timeout: 15 * time.Minute}},
		ExePath:     exe,
		GOOS:        runtime.GOOS,
		GOARCH:      runtime.GOARCH,
		Out:         os.Stdout,
		Replace:     selfupdate.Replace,
	})
}
```

- [ ] **Step 5: 在两个命令表里登记 `update`**

服务端：在 `hub/cmd/ovp-hub` 里搜索注释标记 `// cmd:extend`（规格 19.2），在它上方追加一项：

```go
	command{name: "update", summary: "check GitHub for a newer release and upgrade this binary", run: runUpdate},
```

采集端：在 `agent/cmd/ovp-agent` 里找到 `func table() []command`，在返回的切片末尾追加一项（该结构体为 `command{name, summary string; run func(args []string) int}`）：

```go
		{"update", "check GitHub for a newer release and upgrade this binary", runUpdate},
```

两处的帮助文本都由命令表生成，不需要另外修改。

Run: `go test -tags nowebui ./hub/cmd/ovp-hub/ ./agent/cmd/ovp-agent/ -run TestRunUpdate`
Expected: 两个包都 PASS。

Run: `go run -tags nowebui ./hub/cmd/ovp-hub update --check`（需要能访问 GitHub；仓库还没有发布时也算通过）
Expected: 仓库尚无发布时输出 `Could not check for updates: ghrelease: no published release`，退出码 1；已有发布时输出 `Current version: dev` 和 `Latest version:  x.y.z`，退出码 0。

- [ ] **Step 6: 在 `ovp-hub serve` 的装配里接入更新服务与安装端点**

规格第 19 节规定装配顺序为 `config → secret.Open → store.Open → stream.NewBus → ingest.New → api.New → notify.NewDispatcher → alert.NewEngine（并 RegisterRoutes）→ update（并注册路由）→ maintenance → 启动 HTTP 服务`。在 `hub/cmd/ovp-hub` 的 `serve` 装配里搜索注释标记 `// wire:update`（规格 19.2），在它上方加入下面这段。用到的成员都是规格 19.2 给出的：`a.cfg`、`a.st`、`a.ing`、`a.clk`、`a.log`、`a.mux`（最外层的 `*http.ServeMux`）、`a.background`。

```go
	// --- update: agent binary repository, update checks, install endpoints ---
	agentRepo, err := update.OpenRepo(filepath.Join(a.cfg.DataDir, "agents"))
	if err != nil {
		return fmt.Errorf("open agent repository: %w", err)
	}
	if exe, err := selfupdate.Executable(); err == nil {
		// Releases and Docker images ship an agents/ directory next to ovp-hub.
		n, err := agentRepo.Import(filepath.Join(filepath.Dir(exe), "agents"))
		if err != nil {
			a.log.Warn("could not import bundled agent binaries", "error", err)
		} else if n > 0 {
			a.log.Info("imported bundled agent binaries", "count", n)
		}
	}
	updater := update.New(update.Options{
		Settings:  a.st,
		Devices:   a.st,
		Agents:    a.ing,
		Clock:     a.clk,
		GitHub:    &ghrelease.Client{Repo: meta.Repo, Mirror: a.cfg.Update.GithubMirror, HTTP: &http.Client{Timeout: 15 * time.Minute}},
		Repo:      agentRepo,
		Enabled:   a.cfg.Update.Check,
		Version:   meta.Version,
		PublicURL: a.cfg.PublicURL,
		Logger:    a.log,
	})
	updater.RegisterRoutes(a.api)
	a.background(updater.Run)
	installer.New(installer.Options{Repo: agentRepo, PublicURL: a.cfg.PublicURL, Version: meta.Version}).Register(a.mux)
```

两点说明：
- `a.api` 是计划 4 在 `// wire:api` 处创建的 `*api.Server`（规格 19.3）。`a.api.Handler()` 一次性挂在 `/` 上；`/install.sh`、`/install.ps1`、`/dl/` 以更具体的路径注册在根路由 `a.mux` 上，所以优先于它。
- 这段代码假定所在函数返回 `error`。如果它不返回，按相邻 `// wire:alert` 段处理失败的方式改写 `OpenRepo` 失败的那一行。

`installer` 的处理器不解析 `X-Forwarded-For`：根中间件已按 `trusted_proxies` 改写 `r.RemoteAddr`（规格 19.2）。没有配置 `public_url` 时，它用请求的 `Host` 和 `api.IsHTTPS(r)`（规格 19.3）拼出脚本里的服务端地址；`a.mux` 上的路由同样经过根中间件 `realIP`，所以请求上下文里已有 `NoteForwardedProto` 的结论。

最后接入自升级的确认与回滚。服务端安装在 `/opt/ovp-hub/`，目录属于服务用户（规格 7.7），所以服务进程能删除或恢复同目录下的 `ovp-hub.bak`。找到启动监听的位置：监听成功之后（`net.Listen` 返回成功、开始 `Serve` 之前）调用一次 `Settle(…, nil, …)`；装配或监听失败、即将带错误退出的那条路径上调用一次 `Settle(…, err, …)`：

```go
	selfUpdate := update.SelfUpdate{Pending: selfupdate.Pending, Confirm: selfupdate.Confirm, Rollback: selfupdate.Rollback}

	// right after the listener is bound successfully:
	update.Settle(selfUpdate, nil, a.log)

	// on the path where serve is about to fail with startErr:
	if code := update.Settle(selfUpdate, startErr, a.log); code != 0 {
		os.Exit(code)
	}
```

如果现有代码用的是 `http.Server.ListenAndServe`（监听和服务在一次调用里，无法在两者之间插入代码），把它拆成 `ln, err := net.Listen("tcp", a.cfg.Listen)` + `server.Serve(ln)`（启用了 TLS 时是 `server.ServeTLS(ln, a.cfg.TLSCert, a.cfg.TLSKey)`），在两者之间调用 `Settle`。

需要新增的 import：`net/http`、`os`、`path/filepath`、`github.com/tsix2019/omniviewplus/hub/installer`、`github.com/tsix2019/omniviewplus/hub/update`、`github.com/tsix2019/omniviewplus/internal/ghrelease`、`github.com/tsix2019/omniviewplus/internal/selfupdate`、`github.com/tsix2019/omniviewplus/proto/meta`（已有的不重复加）。

- [ ] **Step 7: 手工验证装配**

Run:

```bash
go build -tags nowebui -o /tmp/ovp-hub ./hub/cmd/ovp-hub
OVP_DATA_DIR=$(mktemp -d) OVP_LISTEN=127.0.0.1:14399 OVP_UPDATE_CHECK=false /tmp/ovp-hub serve &
HUB_PID=$!
curl -fsS --retry 10 --retry-connrefused --retry-delay 1 http://127.0.0.1:14399/healthz
curl -fsS http://127.0.0.1:14399/install.sh | grep -n "HUB_DEFAULT='http://127.0.0.1:14399'"
curl -fsS http://127.0.0.1:14399/install.ps1 | grep -c "HubDefault = 'http://127.0.0.1:14399'"
curl -fsS -o /dev/null -w '%{http_code}\n' http://127.0.0.1:14399/dl/SHA256SUMS
curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:14399/dl/master.key
curl -s -o /dev/null -w '%{http_code}\n' -X POST -H 'Content-Type: application/json' http://127.0.0.1:14399/api/v1/system/update-check
kill $HUB_PID
```

Expected（按顺序）：`/healthz` 成功；`grep -n` 打印出含 `HUB_DEFAULT='http://127.0.0.1:14399'` 的那一行；`1`；`200`；`404`；最后一条是 `409`（尚未初始化，初始化闸门对 `/api/v1/setup` 以外的全部 `/api/v1` 路由返回 `setup_required`）。它不能证明路由已注册，所以再执行一次 setup 后重试：

```bash
# run these two before the kill above
curl -s -o /dev/null -X POST -H 'Content-Type: application/json' -d '{"username":"root","password":"correct horse battery"}' http://127.0.0.1:14399/api/v1/setup
curl -s -o /dev/null -w '%{http_code}\n' -X POST -H 'Content-Type: application/json' http://127.0.0.1:14399/api/v1/system/update-check
```

Expected: `401`（未带会话），**不是** `404`——说明路由已注册且受认证保护。

Run: `go vet -tags nowebui ./... && go test -tags nowebui ./hub/... ./agent/cmd/... ./internal/...`
Expected: 全部通过。

- [ ] **Step 8: 提交**

```bash
git add hub/update/startup.go hub/update/startup_test.go hub/cmd/ovp-hub agent/cmd/ovp-agent
git commit -m "feat: wire update checks, install endpoints and the update subcommand"
```

---

### Task 16: 部署文件（`deploy/`）

**Files:**
- Create: `deploy/Dockerfile.hub`
- Create: `deploy/Dockerfile.agent`
- Create: `deploy/docker-compose.yml`
- Create: `deploy/ovp-hub.service`
- Create: `deploy/install-hub.sh`
- Create: `deploy/nginx.conf.example`
- Test: `deploy/deploy_test.go`

**Interfaces:**
- Consumes: 无 Go 接口。依赖的约定：
  - GoReleaser `dockers_v2` 的构建上下文布局（已对照官方文档）：每个平台一个目录，二进制在 `$TARGETPLATFORM/<binary>`（例如 `linux/arm/v7/ovp-hub`）；`extra_files` 里的路径按原相对路径复制进上下文。Dockerfile 只 `COPY` 预先编译好的二进制，不在镜像里编译。
  - 服务端在启动时导入**可执行文件同目录下的 `agents/`**（Task 15）。
- Produces（Task 17 的 `.goreleaser.yaml` 和服务端发布包依赖这些路径）：
  - 镜像内服务端路径 `/opt/ovp-hub/ovp-hub`，内置采集端目录 `/opt/ovp-hub/agents/`；采集端路径 `/usr/local/bin/ovp-agent`。
  - Dockerfile 期望上下文里有 `build/agents/`（仅 hub）。
  - systemd 安装布局：程序 `/opt/ovp-hub/`（属主 `ovp-hub`），数据 `/var/lib/ovp-hub`，环境文件 `/etc/ovp-hub/ovp-hub.env`，单元 `/etc/systemd/system/ovp-hub.service`，命令软链 `/usr/local/bin/ovp-hub`。
  - `deploy/install-hub.sh` 期望服务端压缩包内有 `ovp-hub`、`agents/`、`deploy/ovp-hub.service`。

`/opt/ovp-hub` 属于服务用户并列入 `ReadWritePaths`：服务端自升级后，新进程需要删除或恢复同目录下的 `.bak`（Task 15 的 `Settle`），所以它必须能写自己的安装目录。

- [ ] **Step 1: 写失败的一致性测试**

`deploy/deploy_test.go`：

```go
// Package deploy holds no code, only this test, which keeps the deployment
// files consistent with each other and with the values fixed by the spec.
package deploy

import (
	"os"
	"strings"
	"testing"
)

func read(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func wantAll(t *testing.T, file, content string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(content, p) {
			t.Errorf("%s: missing %q", file, p)
		}
	}
}

func TestHubDockerfile(t *testing.T) {
	wantAll(t, "Dockerfile.hub", read(t, "Dockerfile.hub"),
		"FROM alpine:",
		"ARG TARGETPLATFORM",
		"COPY $TARGETPLATFORM/ovp-hub /opt/ovp-hub/ovp-hub",
		"COPY build/agents/ /opt/ovp-hub/agents/",
		"OVP_INSTALL_TYPE=docker",
		"OVP_DATA_DIR=/data",
		"USER 10001:10001",
		"VOLUME /data",
		"EXPOSE 4399",
		"HEALTHCHECK",
		"http://127.0.0.1:4399/healthz",
		`ENTRYPOINT ["/opt/ovp-hub/ovp-hub"]`,
	)
}

func TestAgentDockerfile(t *testing.T) {
	wantAll(t, "Dockerfile.agent", read(t, "Dockerfile.agent"),
		"FROM alpine:",
		"ARG TARGETPLATFORM",
		"COPY $TARGETPLATFORM/ovp-agent /usr/local/bin/ovp-agent",
		"OVP_INSTALL_TYPE=docker",
		"USER 10001:10001",
		`ENTRYPOINT ["/usr/local/bin/ovp-agent"]`,
	)
}

func TestSystemdUnitIsHardened(t *testing.T) {
	unit := read(t, "ovp-hub.service")
	wantAll(t, "ovp-hub.service", unit,
		"User=ovp-hub",
		"ExecStart=/opt/ovp-hub/ovp-hub serve",
		"Environment=OVP_DATA_DIR=/var/lib/ovp-hub",
		"EnvironmentFile=-/etc/ovp-hub/ovp-hub.env",
		"Restart=always",
		"NoNewPrivileges=true",
		"ProtectSystem=strict",
		"ProtectHome=true",
		"PrivateTmp=true",
		"PrivateDevices=true",
		"CapabilityBoundingSet=\n",
		"RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX",
		"SystemCallFilter=@system-service",
		"ReadWritePaths=/var/lib/ovp-hub /opt/ovp-hub",
	)
}

func TestInstallHubScriptMatchesUnit(t *testing.T) {
	wantAll(t, "install-hub.sh", read(t, "install-hub.sh"),
		"#!/bin/sh",
		"PREFIX=/opt/ovp-hub",
		"DATA_DIR=/var/lib/ovp-hub",
		"tsix2019/omniviewplus",
		"SHA-256 mismatch",
		"deploy/ovp-hub.service",
		"--github-mirror",
		"--uninstall",
		"--dry-run",
	)
}

func TestComposeAndNginxExamples(t *testing.T) {
	wantAll(t, "docker-compose.yml", read(t, "docker-compose.yml"),
		"ghcr.io/tsix2019/omniviewplus-hub",
		`"4399:4399"`,
		":/data",
	)
	wantAll(t, "nginx.conf.example", read(t, "nginx.conf.example"),
		"proxy_pass http://127.0.0.1:4399",
		"location /ws/agent",
		"proxy_set_header Upgrade $http_upgrade",
		"location /api/v1/stream",
		"proxy_buffering off",
	)
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./deploy/`
Expected: FAIL，`open Dockerfile.hub: no such file or directory`（Windows 上为 `The system cannot find the file specified`）。

- [ ] **Step 3: 写 Dockerfile**

`deploy/Dockerfile.hub`：

```dockerfile
# Built by GoReleaser (dockers_v2). The build context contains the prebuilt
# binary at $TARGETPLATFORM/ovp-hub and the agent binaries in build/agents/.
FROM alpine:3

ARG TARGETPLATFORM

RUN addgroup -g 10001 ovp \
 && adduser -D -H -u 10001 -G ovp ovp \
 && mkdir -p /data \
 && chown 10001:10001 /data

COPY $TARGETPLATFORM/ovp-hub /opt/ovp-hub/ovp-hub
COPY build/agents/ /opt/ovp-hub/agents/

ENV OVP_INSTALL_TYPE=docker \
    OVP_DATA_DIR=/data \
    OVP_LISTEN=:4399

USER 10001:10001
VOLUME /data
EXPOSE 4399

HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
  CMD wget -q -O /dev/null http://127.0.0.1:4399/healthz || exit 1

ENTRYPOINT ["/opt/ovp-hub/ovp-hub"]
CMD ["serve"]
```

`deploy/Dockerfile.agent`：

```dockerfile
# Built by GoReleaser (dockers_v2). The build context contains the prebuilt
# binary at $TARGETPLATFORM/ovp-agent.
FROM alpine:3

ARG TARGETPLATFORM

RUN addgroup -g 10001 ovp \
 && adduser -D -H -u 10001 -G ovp ovp \
 && mkdir -p /var/lib/ovp-agent \
 && chown 10001:10001 /var/lib/ovp-agent

COPY $TARGETPLATFORM/ovp-agent /usr/local/bin/ovp-agent

ENV OVP_INSTALL_TYPE=docker \
    OVP_STATE_DIR=/var/lib/ovp-agent

USER 10001:10001
VOLUME /var/lib/ovp-agent

ENTRYPOINT ["/usr/local/bin/ovp-agent"]
CMD ["run"]
```

- [ ] **Step 4: 写 compose 示例**

`deploy/docker-compose.yml`：

```yaml
# OmniViewPlus hub. Start with:  docker compose up -d
# Then open http://<this-host>:4399 and create the administrator.
services:
  hub:
    image: ghcr.io/tsix2019/omniviewplus-hub:latest
    container_name: ovp-hub
    restart: unless-stopped
    ports:
      - "4399:4399"
    environment:
      # Address users and agents reach the hub at. Used in install commands
      # and notification links. Set it when the hub is behind a reverse proxy.
      OVP_PUBLIC_URL: ""
      # Comma-separated CIDRs of reverse proxies whose X-Forwarded-* headers are trusted.
      OVP_TRUSTED_PROXIES: ""
      # Set to "false" to never contact GitHub for update checks.
      OVP_UPDATE_CHECK: "true"
    volumes:
      - ovp-hub-data:/data

  # Optional: monitor the Docker host itself with the agent image.
  # Create an enrollment token in the panel first, then uncomment.
  # agent:
  #   image: ghcr.io/tsix2019/omniviewplus-agent:latest
  #   container_name: ovp-agent
  #   restart: unless-stopped
  #   network_mode: host
  #   pid: host
  #   environment:
  #     OVP_HUB: "http://127.0.0.1:4399"
  #     OVP_ENROLL_TOKEN: "ovp_enr_..."
  #     HOST_PROC: /host/proc
  #     HOST_SYS: /host/sys
  #     HOST_ETC: /host/root/etc
  #   volumes:
  #     - /proc:/host/proc:ro
  #     - /sys:/host/sys:ro
  #     - /:/host/root:ro
  #     - ovp-agent-state:/var/lib/ovp-agent

volumes:
  ovp-hub-data:
  # ovp-agent-state:
```

- [ ] **Step 5: 写 systemd 单元**

`deploy/ovp-hub.service`：

```ini
[Unit]
Description=OmniViewPlus hub
Documentation=https://tsix2019.github.io/omniviewplus/
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=ovp-hub
Group=ovp-hub
Environment=OVP_DATA_DIR=/var/lib/ovp-hub
EnvironmentFile=-/etc/ovp-hub/ovp-hub.env
ExecStart=/opt/ovp-hub/ovp-hub serve
Restart=always
RestartSec=3
LimitNOFILE=65536
UMask=0027

# Filesystem
StateDirectory=ovp-hub
StateDirectoryMode=0750
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
PrivateDevices=true
# The data directory, plus the install directory so a self-update can be
# confirmed or rolled back by the new process.
ReadWritePaths=/var/lib/ovp-hub /opt/ovp-hub

# Privileges
NoNewPrivileges=true
CapabilityBoundingSet=
AmbientCapabilities=
RestrictSUIDSGID=true
LockPersonality=true
MemoryDenyWriteExecute=true
RestrictRealtime=true
RestrictNamespaces=true

# Kernel
ProtectKernelTunables=true
ProtectKernelModules=true
ProtectKernelLogs=true
ProtectControlGroups=true
ProtectClock=true
ProtectHostname=true

# Network and system calls
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX
SystemCallArchitectures=native
SystemCallFilter=@system-service

[Install]
WantedBy=multi-user.target
```

- [ ] **Step 6: 写服务端安装脚本**

`deploy/install-hub.sh`：

```sh
#!/bin/sh
# OmniViewPlus hub installer for Linux with systemd.
#
#   curl -fsSL https://raw.githubusercontent.com/tsix2019/omniviewplus/main/deploy/install-hub.sh | sudo sh
#
# Downloads the latest release from GitHub, verifies its SHA-256, installs it
# to /opt/ovp-hub and starts the ovp-hub service. Running it again upgrades.
set -eu

REPO='tsix2019/omniviewplus'
PREFIX=/opt/ovp-hub
DATA_DIR=/var/lib/ovp-hub
ENV_DIR=/etc/ovp-hub
UNIT=/etc/systemd/system/ovp-hub.service
LINK=/usr/local/bin/ovp-hub

MIRROR=''
UNINSTALL=0
PURGE=0
DRY_RUN=0
TMP=''
ARCH=''

log() { printf 'ovp-install-hub: %s\n' "$*"; }
die() {
  printf 'ovp-install-hub: error: %s\n' "$*" >&2
  exit 1
}

usage() {
  cat <<'EOF'
Usage: install-hub.sh [options]

  --github-mirror URL   prefix for GitHub download URLs
  --uninstall           stop and remove the service and program files
  --purge               with --uninstall: also delete the data directory
  --dry-run             print what would be done without changing anything
  -h, --help            show this help
EOF
}

while [ $# -gt 0 ]; do
  case "$1" in
    --github-mirror)
      [ $# -ge 2 ] || die "--github-mirror needs a value"
      MIRROR="$2"
      shift 2
      ;;
    --github-mirror=*) MIRROR="${1#*=}"; shift ;;
    --uninstall) UNINSTALL=1; shift ;;
    --purge) PURGE=1; shift ;;
    --dry-run) DRY_RUN=1; shift ;;
    -h | --help) usage; exit 0 ;;
    *) die "unknown option: $1 (see --help)" ;;
  esac
done
MIRROR="${MIRROR%/}"

run() {
  if [ "$DRY_RUN" -eq 1 ]; then
    log "[dry-run] $*"
  else
    "$@"
  fi
}

fetch() {
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL -o "$2" "$1"
  elif command -v wget >/dev/null 2>&1; then
    wget -q -O "$2" "$1"
  else
    die "need curl or wget to download files"
  fi
}

sha256_of() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | cut -d ' ' -f 1
  elif command -v openssl >/dev/null 2>&1; then
    openssl dgst -sha256 "$1" | sed 's/^.*= *//'
  else
    die "need sha256sum or openssl to verify downloads"
  fi
}

[ "$(uname -s)" = Linux ] || die "this installer supports Linux only; use Docker on other systems"
case "$(uname -m)" in
  x86_64 | amd64) ARCH=amd64 ;;
  aarch64 | arm64) ARCH=arm64 ;;
  armv7* | armv8l) ARCH=armv7 ;;
  *) die "the hub is not built for $(uname -m); supported: amd64, arm64, armv7" ;;
esac
if [ "$DRY_RUN" -eq 0 ]; then
  [ -d /run/systemd/system ] || die "systemd is required; use Docker on systems without it"
  [ "$(id -u)" -eq 0 ] || die "please run as root (for example with sudo)"
fi

if [ "$UNINSTALL" -eq 1 ]; then
  run systemctl disable --now ovp-hub.service || true
  run rm -f "$UNIT" "$LINK"
  run systemctl daemon-reload
  run rm -rf "$PREFIX"
  if [ "$PURGE" -eq 1 ]; then
    run rm -rf "$DATA_DIR" "$ENV_DIR"
    log "ovp-hub and its data were removed"
  else
    log "ovp-hub was removed; data kept in $DATA_DIR (use --purge to delete it)"
  fi
  exit 0
fi

BASE="https://github.com/$REPO/releases/latest/download"
if [ -n "$MIRROR" ]; then
  BASE="$MIRROR/$BASE"
fi

if [ "$DRY_RUN" -eq 1 ]; then
  log "[dry-run] download $BASE/SHA256SUMS and the newest ovp-hub for linux_$ARCH"
  log "[dry-run] verify SHA-256, install to $PREFIX, create user ovp-hub"
  log "[dry-run] install $UNIT, then: systemctl enable --now ovp-hub.service"
  exit 0
fi

TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT
trap 'exit 1' INT TERM

fetch "$BASE/SHA256SUMS" "$TMP/sums" || die "could not download SHA256SUMS from $BASE"
line=$(grep -E "^[0-9a-f]{64}  ovp-hub_[^ /]+_linux_${ARCH}\\.tar\\.gz\$" "$TMP/sums" | tail -n 1) || line=''
[ -n "$line" ] || die "the latest release has no ovp-hub for linux_$ARCH"
want=${line%% *}
file=${line##* }
fetch "$BASE/$file" "$TMP/$file" || die "could not download $file"
got=$(sha256_of "$TMP/$file")
[ "$got" = "$want" ] || die "SHA-256 mismatch for $file: want $want, got $got"

mkdir "$TMP/x"
tar -xzf "$TMP/$file" -C "$TMP/x"
[ -f "$TMP/x/ovp-hub" ] || die "$file does not contain ovp-hub"
[ -f "$TMP/x/deploy/ovp-hub.service" ] || die "$file does not contain deploy/ovp-hub.service"
log "downloaded and verified $file"

if ! id ovp-hub >/dev/null 2>&1; then
  if command -v useradd >/dev/null 2>&1; then
    useradd --system --user-group --home-dir "$DATA_DIR" --no-create-home --shell /usr/sbin/nologin ovp-hub
  else
    addgroup -S ovp-hub
    adduser -S -D -H -h "$DATA_DIR" -s /sbin/nologin -G ovp-hub ovp-hub
  fi
fi

mkdir -p "$PREFIX/agents" "$ENV_DIR"
cp "$TMP/x/ovp-hub" "$PREFIX/ovp-hub.new"
chmod 0755 "$PREFIX/ovp-hub.new"
mv -f "$PREFIX/ovp-hub.new" "$PREFIX/ovp-hub"
if [ -d "$TMP/x/agents" ]; then
  cp "$TMP/x/agents/"* "$PREFIX/agents/"
fi
chown -R ovp-hub:ovp-hub "$PREFIX"
ln -sf "$PREFIX/ovp-hub" "$LINK"

if [ ! -f "$ENV_DIR/ovp-hub.env" ]; then
  cat >"$ENV_DIR/ovp-hub.env" <<'EOF'
# OmniViewPlus hub settings. Restart after editing: systemctl restart ovp-hub
# Full reference: https://tsix2019.github.io/omniviewplus/
#OVP_LISTEN=:4399
#OVP_PUBLIC_URL=https://mon.example.com
#OVP_TRUSTED_PROXIES=127.0.0.1/32
#OVP_UPDATE_CHECK=true
#OVP_GITHUB_MIRROR=
EOF
  chmod 0640 "$ENV_DIR/ovp-hub.env"
  chown root:ovp-hub "$ENV_DIR/ovp-hub.env"
fi

cp "$TMP/x/deploy/ovp-hub.service" "$UNIT"
chmod 0644 "$UNIT"
systemctl daemon-reload
systemctl enable ovp-hub.service >/dev/null 2>&1
systemctl restart ovp-hub.service

"$PREFIX/ovp-hub" version
log "ovp-hub is running. Open http://<this-host>:4399 to create the administrator."
log "Settings: $ENV_DIR/ovp-hub.env   Data: $DATA_DIR   Logs: journalctl -u ovp-hub"
```

- [ ] **Step 7: 写 nginx 示例**

`deploy/nginx.conf.example`：

```nginx
# OmniViewPlus hub behind nginx with TLS.
#
# On the hub, set:
#   OVP_PUBLIC_URL=https://mon.example.com
#   OVP_TRUSTED_PROXIES=127.0.0.1/32
#   OVP_LISTEN=127.0.0.1:4399        (optional: do not expose the plain port)

map $http_upgrade $connection_upgrade {
    default upgrade;
    ''      close;
}

server {
    listen 80;
    server_name mon.example.com;
    return 301 https://$host$request_uri;
}

server {
    listen 443 ssl;
    http2 on;
    server_name mon.example.com;

    ssl_certificate     /etc/letsencrypt/live/mon.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/mon.example.com/privkey.pem;

    client_max_body_size 2m;

    proxy_http_version 1.1;
    proxy_set_header Host              $host;
    proxy_set_header X-Real-IP         $remote_addr;
    proxy_set_header X-Forwarded-For   $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;

    # Web panel, REST API, install scripts, agent downloads.
    location / {
        proxy_pass http://127.0.0.1:4399;
    }

    # Agent connections: long-lived WebSocket.
    location /ws/agent {
        proxy_pass http://127.0.0.1:4399;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection $connection_upgrade;
        proxy_read_timeout 120s;
        proxy_send_timeout 120s;
    }

    # Live updates: Server-Sent Events must not be buffered.
    location /api/v1/stream {
        proxy_pass http://127.0.0.1:4399;
        proxy_set_header Connection '';
        proxy_buffering off;
        proxy_cache off;
        proxy_read_timeout 1h;
    }
}
```

- [ ] **Step 8: 运行测试与静态检查**

Run: `go test ./deploy/`
Expected: `ok  github.com/tsix2019/omniviewplus/deploy`。

Run: `shellcheck -s sh deploy/install-hub.sh && sh deploy/install-hub.sh --dry-run`
Expected: shellcheck 无输出；dry-run 在 Linux amd64 上打印三行 `ovp-install-hub: [dry-run] ...`，其中第一行含 `https://github.com/tsix2019/omniviewplus/releases/latest/download/SHA256SUMS` 和 `linux_amd64`，退出码 0。（在 macOS 上会报 `this installer supports Linux only`，属预期。）

Run（装有 Docker 的机器）: `docker compose -f deploy/docker-compose.yml config -q`
Expected: 无输出，退出码 0。

Run（装有 systemd 的机器，可选）: `systemd-analyze verify deploy/ovp-hub.service 2>&1 | grep -v "ovp-hub.*is not executable" || true`
Expected: 除了「可执行文件不存在」之外没有其他告警。

- [ ] **Step 9: 提交**

```bash
git add deploy
git commit -m "build(deploy): add Dockerfiles, compose file, systemd unit, hub installer and nginx example"
```

---

### Task 17: GoReleaser 配置与采集端打包钩子

**Files:**
- Create: `scripts/bundleagent/main.go`
- Test: `scripts/bundleagent/main_test.go`
- Create: `scripts/embed-web.sh`
- Create: `.goreleaser.yaml`
- Modify: `.gitignore`（追加三行）

**Interfaces:**
- Consumes:
  - Task 7 的 `update.AgentFileName(version, goos, arch string) string`、`update.ParseAgentFileName(name string) (version, goos, arch string, ok bool)`（命名的唯一来源）
  - Task 1 的命令 `go run ./internal/ghrelease/cmd/relsign sign -in FILE -out FILE`（读环境变量 `OVP_RELEASE_SIGNING_KEY`）
  - Task 16 的 `deploy/Dockerfile.hub`、`deploy/Dockerfile.agent`、`deploy/ovp-hub.service`
  - `proto/meta` 的 `Version`、`Commit`、`Date` 变量（`-ldflags -X` 注入）
  - 网页面板计划的约定：`web/` 下 `pnpm run build` 产出 `web/dist`；`hub/webui` 通过 `//go:embed all:dist` 嵌入 `hub/webui/dist`
- Produces:
  - 命令 `go run ./scripts/bundleagent clean -out DIR` 与 `go run ./scripts/bundleagent add -path BIN -target TARGET -version VERSION -out DIR`
  - `scripts/embed-web.sh`：构建前端并复制到 `hub/webui/dist`（CI 与发布流水线调用）
  - `.goreleaser.yaml`：`goreleaser release` 产出 `dist/` 下 11 个采集端压缩包、6 个服务端压缩包、`SHA256SUMS`、`SHA256SUMS.sig`，以及两个多架构镜像

GoReleaser 事实（已对照 goreleaser.com 当前文档，最新版 v2.20）：
- 配置文件以 `version: 2` 开头。
- 多架构镜像用 `dockers_v2`（v2.12 引入；文档注明该名称是暂定的，v3 时会取代 `dockers` 和 `docker_manifests`）。键：`id`、`ids`、`dockerfile`、`images`、`tags`、`platforms`、`extra_files`、`labels`、`sbom`。快照模式下不推送，而是按平台分别构建并给标签加平台后缀。
- 压缩包用 `archives[].ids`（v2.8 起，取代 `builds`）、`formats`（v2.6 起，取代单数的 `format`）、`format_overrides[].formats`；`files` 条目支持 `src`/`dst`/`strip_parent`。
- 校验和文件名用 `checksum.name_template`。`signs` 的 `artifacts: checksum` 只签校验和文件，`${artifact}`、`${signature}` 是可用变量。
- 构建钩子 `builds[].hooks.post` 对每个目标运行一次，可用模板变量 `.Path`（二进制绝对路径）、`.Target`（如 `linux_arm_7`、`linux_mipsle_softfloat`、`linux_amd64_v1`）。
- `--snapshot` 等价于 `--skip=announce,publish,validate`；另可 `--skip=sign`、`--skip=docker`。
- `release.mode: keep-existing`（默认值）：标签对应的发布已存在且有正文时保留其正文——这里的发布和正文由 release-please 创建。

- [ ] **Step 1: 写 `bundleagent` 的失败测试**

`scripts/bundleagent/main_test.go`：

```go
package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestParseTarget(t *testing.T) {
	for target, want := range map[string][2]string{
		"linux_amd64_v1":         {"linux", "amd64"},
		"linux_arm64_v8.0":       {"linux", "arm64"},
		"linux_arm_7":            {"linux", "armv7"},
		"linux_386_sse2":         {"linux", "386"},
		"linux_riscv64_rva20u64": {"linux", "riscv64"},
		"linux_mipsle_softfloat": {"linux", "mipsle"},
		"linux_mips_softfloat":   {"linux", "mips"},
		"windows_amd64_v1":       {"windows", "amd64"},
		"windows_arm64_v8.0":     {"windows", "arm64"},
		"darwin_amd64_v1":        {"darwin", "amd64"},
		"darwin_arm64":           {"darwin", "arm64"},
	} {
		goos, arch, err := parseTarget(target)
		if err != nil || goos != want[0] || arch != want[1] {
			t.Errorf("parseTarget(%q) = %q, %q, %v; want %q, %q", target, goos, arch, err, want[0], want[1])
		}
	}
	for _, bad := range []string{"", "linux", "linux_arm", "linux_arm_6"} {
		if _, _, err := parseTarget(bad); err == nil {
			t.Errorf("parseTarget(%q) should fail", bad)
		}
	}
}

func TestAddAndClean(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "build", "agents")
	bin := filepath.Join(dir, "ovp-agent")
	os.WriteFile(bin, []byte("binary"), 0o755)
	var stderr bytes.Buffer

	if code := run([]string{"add", "-path", bin, "-target", "linux_arm_7", "-version", "0.2.0", "-out", out}, &stderr); code != 0 {
		t.Fatalf("add: exit %d: %s", code, stderr.String())
	}
	if code := run([]string{"add", "-path", bin, "-target", "windows_amd64_v1", "-version", "0.2.0", "-out", out}, &stderr); code != 0 {
		t.Fatalf("add windows: exit %d: %s", code, stderr.String())
	}
	for _, name := range []string{"ovp-agent_0.2.0_linux_armv7", "ovp-agent_0.2.0_windows_amd64.exe"} {
		if b, err := os.ReadFile(filepath.Join(out, name)); err != nil || string(b) != "binary" {
			t.Errorf("%s: %q, %v", name, b, err)
		}
	}

	if code := run([]string{"add", "-path", bin, "-target", "plan9_amd64_v1", "-version", "0.2.0", "-out", out}, &stderr); code == 0 {
		t.Error("an unsupported platform must be rejected")
	}
	if code := run([]string{"add", "-path", bin, "-target", "linux_amd64_v1", "-version", "not-a-version", "-out", out}, &stderr); code == 0 {
		t.Error("an invalid version must be rejected")
	}

	if code := run([]string{"clean", "-out", out}, &stderr); code != 0 {
		t.Fatalf("clean: exit %d: %s", code, stderr.String())
	}
	entries, err := os.ReadDir(out)
	if err != nil || len(entries) != 0 {
		t.Errorf("after clean: %d entries, err %v; want an empty directory", len(entries), err)
	}
}

func TestUnknownCommand(t *testing.T) {
	var stderr bytes.Buffer
	if code := run([]string{"bogus"}, &stderr); code != 2 {
		t.Errorf("exit %d, want 2", code)
	}
}
```

Run: `go test ./scripts/bundleagent/`
Expected: 编译失败，`undefined: parseTarget`、`undefined: run`。

- [ ] **Step 2: 实现 `bundleagent`**

`scripts/bundleagent/main.go`：

```go
// Command bundleagent collects cross-compiled agent binaries under the file
// names the hub serves from /dl/. GoReleaser runs it as a build hook so that
// the hub archive and the hub image can ship every agent.
//
//	bundleagent clean -out DIR
//	bundleagent add -path BIN -target GORELEASER_TARGET -version VERSION -out DIR
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/tsix2019/omniviewplus/hub/update"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stderr))
}

// parseTarget turns a GoReleaser build target such as "linux_arm_7" or
// "linux_mipsle_softfloat" into the OS and release arch name.
func parseTarget(target string) (goos, arch string, err error) {
	parts := strings.Split(target, "_")
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("malformed target %q", target)
	}
	goos, arch = parts[0], parts[1]
	if arch == "arm" {
		if len(parts) < 3 || !strings.HasPrefix(parts[2], "7") {
			return "", "", fmt.Errorf("target %q: only ARMv7 is supported", target)
		}
		arch = "armv7"
	}
	return goos, arch, nil
}

func run(args []string, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: bundleagent clean|add [flags]")
		return 2
	}
	fs := flag.NewFlagSet("bundleagent "+args[0], flag.ContinueOnError)
	fs.SetOutput(stderr)
	out := fs.String("out", "build/agents", "output directory")
	path := fs.String("path", "", "agent binary to add")
	target := fs.String("target", "", "GoReleaser build target, e.g. linux_arm_7")
	version := fs.String("version", "", "release version without a v prefix")
	fail := func(err error) int {
		fmt.Fprintln(stderr, "bundleagent:", err)
		return 1
	}
	switch args[0] {
	case "clean":
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		if err := os.RemoveAll(*out); err != nil {
			return fail(err)
		}
		if err := os.MkdirAll(*out, 0o755); err != nil {
			return fail(err)
		}
		return 0
	case "add":
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		goos, arch, err := parseTarget(*target)
		if err != nil {
			return fail(err)
		}
		name := update.AgentFileName(*version, goos, arch)
		if _, _, _, ok := update.ParseAgentFileName(name); !ok {
			return fail(fmt.Errorf("%q is not a file name the hub would serve (target %s, version %s)", name, *target, *version))
		}
		if err := copyFile(*path, filepath.Join(*out, name)); err != nil {
			return fail(err)
		}
		return 0
	default:
		fmt.Fprintf(stderr, "bundleagent: unknown command %q\n", args[0])
		return 2
	}
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
```

Run: `go test ./scripts/bundleagent/`
Expected: `ok  github.com/tsix2019/omniviewplus/scripts/bundleagent`。

- [ ] **Step 3: 写前端嵌入脚本**

`scripts/embed-web.sh`：

```sh
#!/bin/sh
# Builds the web panel and copies it to where hub/webui embeds it.
# Needs Node 22 and pnpm 10 on PATH.
set -eu
cd "$(dirname "$0")/.."

pnpm --dir web install --frozen-lockfile
pnpm --dir web run build
rm -rf hub/webui/dist
cp -R web/dist hub/webui/dist
echo "embed-web: copied web/dist to hub/webui/dist"
```

- [ ] **Step 4: 更新 `.gitignore`**

在仓库根目录 `.gitignore` 末尾追加（已存在的行不要重复）：

```gitignore
# release tooling
/dist/
/build/
/hub/webui/dist/
```

`/hub/webui/dist/` 必须被忽略：GoReleaser 在工作区有未提交改动时拒绝发布，而 `scripts/embed-web.sh` 会往这里写文件。计划 1 建立的 `.gitignore` 已经忽略了它（规格 19.1；`nowebui` 标签下的占位页面在 `hub/webui/placeholder/`，是入库的），所以这一行若已存在就不要重复添加。用 `git check-ignore -q hub/webui/dist/index.html && echo ignored` 确认，应输出 `ignored`。

- [ ] **Step 5: 写 `.goreleaser.yaml`**

```yaml
# yaml-language-server: $schema=https://goreleaser.com/static/schema.json
# GoReleaser v2. Checked with: goreleaser check
version: 2
project_name: omniviewplus

before:
  hooks:
    # Start every run with an empty agent bundle.
    - go run ./scripts/bundleagent clean -out build/agents

builds:
  - id: agent
    main: ./agent/cmd/ovp-agent
    binary: ovp-agent
    env:
      - CGO_ENABLED=0
    flags:
      - -trimpath
    ldflags:
      - -s -w
      - -X github.com/tsix2019/omniviewplus/proto/meta.Version={{ .Version }}
      - -X github.com/tsix2019/omniviewplus/proto/meta.Commit={{ .ShortCommit }}
      - -X github.com/tsix2019/omniviewplus/proto/meta.Date={{ time "2006-01-02" }}
    goos:
      - linux
      - windows
      - darwin
    goarch:
      - amd64
      - arm64
      - arm
      - "386"
      - riscv64
      - mipsle
      - mips
    goarm:
      - "7"
    gomips:
      - softfloat
    ignore:
      - goos: windows
        goarch: arm
      - goos: windows
        goarch: "386"
      - goos: windows
        goarch: riscv64
      - goos: windows
        goarch: mipsle
      - goos: windows
        goarch: mips
      - goos: darwin
        goarch: arm
      - goos: darwin
        goarch: "386"
      - goos: darwin
        goarch: riscv64
      - goos: darwin
        goarch: mipsle
      - goos: darwin
        goarch: mips
    hooks:
      post:
        # Copy each agent to build/agents/ovp-agent_<version>_<os>_<arch>[.exe]
        # so the hub archive and image can bundle it. GOOS/GOARCH are reset so
        # that "go run" builds the helper for the build machine, not the target.
        - cmd: go run ./scripts/bundleagent add -path "{{ .Path }}" -target "{{ .Target }}" -version "{{ .Version }}" -out build/agents
          env:
            - GOOS={{ .Runtime.Goos }}
            - GOARCH={{ .Runtime.Goarch }}

  - id: hub
    main: ./hub/cmd/ovp-hub
    binary: ovp-hub
    env:
      - CGO_ENABLED=0
    flags:
      - -trimpath
    ldflags:
      - -s -w
      - -X github.com/tsix2019/omniviewplus/proto/meta.Version={{ .Version }}
      - -X github.com/tsix2019/omniviewplus/proto/meta.Commit={{ .ShortCommit }}
      - -X github.com/tsix2019/omniviewplus/proto/meta.Date={{ time "2006-01-02" }}
    goos:
      - linux
      - windows
      - darwin
    goarch:
      - amd64
      - arm64
      - arm
    goarm:
      - "7"
    ignore:
      - goos: windows
        goarch: arm64
      - goos: windows
        goarch: arm
      - goos: darwin
        goarch: arm

archives:
  - id: agent
    ids:
      - agent
    name_template: "ovp-agent_{{ .Version }}_{{ .Os }}_{{ .Arch }}{{ if .Arm }}v{{ .Arm }}{{ end }}"
    formats:
      - tar.gz
    format_overrides:
      - goos: windows
        formats:
          - zip
    files:
      - LICENSE*
      - NOTICE*

  - id: hub
    ids:
      - hub
    name_template: "ovp-hub_{{ .Version }}_{{ .Os }}_{{ .Arch }}{{ if .Arm }}v{{ .Arm }}{{ end }}"
    formats:
      - tar.gz
    format_overrides:
      - goos: windows
        formats:
          - zip
    files:
      - LICENSE*
      - NOTICE*
      - deploy/ovp-hub.service
      # Every agent binary, served by the hub under /dl/.
      - src: build/agents/*
        dst: agents
        strip_parent: true

checksum:
  name_template: SHA256SUMS
  algorithm: sha256

signs:
  # Signs SHA256SUMS with the Ed25519 key in $OVP_RELEASE_SIGNING_KEY and
  # uploads the result as SHA256SUMS.sig.
  - id: sha256sums
    cmd: go
    args:
      - run
      - ./internal/ghrelease/cmd/relsign
      - sign
      - -in
      - "${artifact}"
      - -out
      - "${signature}"
    artifacts: checksum
    signature: "${artifact}.sig"

snapshot:
  version_template: "{{ incpatch .Version }}-dev"

changelog:
  # Release notes are written by release-please.
  disable: true

release:
  github:
    owner: tsix2019
    name: omniviewplus
  # The release already exists (created by release-please); keep its notes.
  mode: keep-existing
  replace_existing_artifacts: true

dockers_v2:
  - id: hub
    ids:
      - hub
    dockerfile: deploy/Dockerfile.hub
    images:
      - ghcr.io/tsix2019/omniviewplus-hub
    tags:
      - "{{ .Version }}"
      - latest
    platforms:
      - linux/amd64
      - linux/arm64
      - linux/arm/v7
    extra_files:
      - build/agents
    sbom: false
    labels:
      org.opencontainers.image.title: OmniViewPlus hub
      org.opencontainers.image.source: https://github.com/tsix2019/omniviewplus
      org.opencontainers.image.url: https://tsix2019.github.io/omniviewplus/
      org.opencontainers.image.licenses: Apache-2.0
      org.opencontainers.image.version: "{{ .Version }}"
      org.opencontainers.image.revision: "{{ .FullCommit }}"

  - id: agent
    ids:
      - agent
    dockerfile: deploy/Dockerfile.agent
    images:
      - ghcr.io/tsix2019/omniviewplus-agent
    tags:
      - "{{ .Version }}"
      - latest
    platforms:
      - linux/amd64
      - linux/arm64
      - linux/arm/v7
      - linux/386
      - linux/riscv64
    sbom: false
    labels:
      org.opencontainers.image.title: OmniViewPlus agent
      org.opencontainers.image.source: https://github.com/tsix2019/omniviewplus
      org.opencontainers.image.url: https://tsix2019.github.io/omniviewplus/
      org.opencontainers.image.licenses: Apache-2.0
      org.opencontainers.image.version: "{{ .Version }}"
      org.opencontainers.image.revision: "{{ .FullCommit }}"
```

- [ ] **Step 6: 校验配置并跑快照构建**

安装 GoReleaser v2（任选其一）：`go install github.com/goreleaser/goreleaser/v2@latest`，或从 <https://github.com/goreleaser/goreleaser/releases> 下载 v2.20 以上版本。

Run: `goreleaser check`
Expected: 末行 `1 configuration file(s) validated`，没有 deprecation 提示。如果某个键被报为未知或已弃用，以 `goreleaser check` 的提示和 goreleaser.com 当前文档为准修正，不要凭记忆改。

Run（需要已完成网页面板计划；本地没有 Docker 时加 `,docker`）:

```bash
sh scripts/embed-web.sh
goreleaser release --snapshot --clean --skip=sign,docker
ls dist/ovp-agent_*.tar.gz dist/ovp-agent_*.zip | wc -l
ls dist/ovp-hub_*.tar.gz dist/ovp-hub_*.zip | wc -l
wc -l < dist/SHA256SUMS
tar -tzf dist/ovp-hub_*_linux_amd64.tar.gz | sort
```

Expected：三个数字依次为 `11`、`6`、`17`；服务端压缩包清单包含 `ovp-hub`、`deploy/ovp-hub.service` 和 11 个 `agents/ovp-agent_<version>_<os>_<arch>` 文件（`linux` 的 `amd64`、`arm64`、`armv7`、`386`、`riscv64`、`mipsle`、`mips`；`windows` 的 `amd64.exe`、`arm64.exe`；`darwin` 的 `amd64`、`arm64`）。文件名里出现的是 `armv7`、`mipsle`、`mips`，没有 `arm_7`、`softfloat` 之类的后缀。

Run: `./dist/hub_linux_amd64_v1/ovp-hub version`（Linux amd64 上；目录名以 `dist/artifacts.json` 中的实际路径为准）
Expected: 第一行形如 `ovp-hub 0.0.1-dev (commit abc1234, built 2026-12-10)`——版本、提交、日期都已注入，不是 `dev`/`none`/`unknown`。

- [ ] **Step 7: 提交**

```bash
git add scripts/bundleagent scripts/embed-web.sh .goreleaser.yaml .gitignore
git commit -m "build: add GoReleaser config with bundled agents and multi-arch images"
```

---

### Task 18: 扩展 `ci.yml`

**Files:**
- Modify: `.github/workflows/ci.yml`（在 `jobs:` 下追加 7 个 job）

**Interfaces:**
- Consumes:
  - 已有的 `ci.yml`（计划 1：`go vet`、三个系统上的 `go test`、生成代码检查），其 `on:` 触发条件为每次推送和 PR。本任务不改已有 job。
  - `ovp-agent diagnose`、`ovp-agent version` 子命令（计划 2）
  - 网页面板计划的约定：`web/package.json` 有脚本 `typecheck`、`test`、`build`；语言包键一致性检查包含在 `test` 里（规格 14.3）
  - Task 10 的 `proto/openapilint`；Task 11/12/16 的脚本；Task 17 的 `.goreleaser.yaml`、`scripts/embed-web.sh`；Task 20–22 的 `internal/e2e`（构建标签 `e2e`）
- Produces: job `cross-compile`、`qemu-smoke`、`web`、`openapi`、`scripts`、`e2e`、`snapshot`。

Actions 版本（2026-12 查证的最新主版本）：`actions/checkout@v7`、`actions/setup-go@v7`、`actions/setup-node@v7`、`pnpm/action-setup@v6`、`docker/setup-qemu-action@v4`、`docker/setup-buildx-action@v4`、`goreleaser/goreleaser-action@v7`。如果已有的 job 用的是更旧的主版本，把它们一并升到这里的版本，保持全文件一致。

QEMU 说明：`docker/setup-qemu-action` 注册的 binfmt 处理器不包含 32 位 `mipsle`，所以冒烟测试用发行版自带的 `qemu-user-static`（提供 `qemu-mipsel-static`、`qemu-arm-static`）显式运行；`docker/setup-qemu-action` 只用于快照构建里的多架构镜像。

- [ ] **Step 1: 追加 job**

在 `.github/workflows/ci.yml` 的 `jobs:` 映射末尾追加下面的内容（保持与已有 job 相同的两格缩进）：

```yaml
  cross-compile:
    name: Cross-compile all targets
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
      - uses: actions/setup-go@v7
        with:
          go-version-file: go.mod
      - name: Build every release target
        env:
          CGO_ENABLED: "0"
        run: |
          set -eu
          build() {
            echo "::group::$3 $1/$2"
            GOOS="$1" GOARCH="$2" GOARM=7 GOMIPS=softfloat \
              go build -tags nowebui -trimpath -ldflags "-s -w" -o /dev/null "$3"
            echo "::endgroup::"
          }
          for t in linux/amd64 linux/arm64 linux/arm linux/386 linux/riscv64 linux/mipsle linux/mips \
                   windows/amd64 windows/arm64 darwin/amd64 darwin/arm64; do
            build "${t%/*}" "${t#*/}" ./agent/cmd/ovp-agent
          done
          for t in linux/amd64 linux/arm64 linux/arm windows/amd64 darwin/amd64 darwin/arm64; do
            build "${t%/*}" "${t#*/}" ./hub/cmd/ovp-hub
          done

  qemu-smoke:
    name: QEMU smoke test (mipsle, armv7)
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
      - uses: actions/setup-go@v7
        with:
          go-version-file: go.mod
      - name: Install QEMU user-mode emulators
        run: |
          sudo apt-get update
          sudo apt-get install -y --no-install-recommends qemu-user-static
      - name: Build the agent for mipsle (softfloat) and armv7
        env:
          CGO_ENABLED: "0"
        run: |
          set -eu
          GOOS=linux GOARCH=mipsle GOMIPS=softfloat go build -trimpath -ldflags "-s -w" -o ovp-agent-mipsle ./agent/cmd/ovp-agent
          GOOS=linux GOARCH=arm GOARM=7 go build -trimpath -ldflags "-s -w" -o ovp-agent-armv7 ./agent/cmd/ovp-agent
      - name: Run ovp-agent under QEMU
        run: |
          set -eu
          qemu-mipsel-static ./ovp-agent-mipsle version
          qemu-mipsel-static ./ovp-agent-mipsle diagnose
          qemu-arm-static ./ovp-agent-armv7 version
          qemu-arm-static ./ovp-agent-armv7 diagnose
      - name: Check the mipsle binary size (acceptance criterion 4, about 8 MB)
        run: |
          size=$(stat -c %s ovp-agent-mipsle)
          echo "ovp-agent linux/mipsle: $size bytes"
          test "$size" -le 8388608

  web:
    name: Web panel (typecheck, test, build)
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
      - uses: pnpm/action-setup@v6
        with:
          version: 10
      - uses: actions/setup-node@v7
        with:
          node-version: 22
      - run: pnpm --dir web install --frozen-lockfile
      - run: pnpm --dir web run typecheck
      # Includes the check that zh-CN.json and en.json have identical keys.
      - run: pnpm --dir web run test
      - run: pnpm --dir web run build

  openapi:
    name: OpenAPI lint
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
      - uses: actions/setup-go@v7
        with:
          go-version-file: go.mod
      - run: go test -count=1 ./proto/openapilint/

  scripts:
    name: Install scripts (shellcheck, dash, busybox, PowerShell)
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
      - name: Install shells and shellcheck
        run: |
          sudo apt-get update
          sudo apt-get install -y --no-install-recommends shellcheck dash busybox-static
      - name: shellcheck
        run: shellcheck -s sh hub/installer/install.sh deploy/install-hub.sh scripts/embed-web.sh
      - name: Syntax check with dash and busybox ash
        run: |
          set -eu
          for f in hub/installer/install.sh deploy/install-hub.sh; do
            dash -n "$f"
            busybox sh -n "$f"
          done
      - name: Dry run under busybox ash
        run: |
          set -eu
          busybox sh hub/installer/install.sh --hub https://mon.example.com --enroll-token dummy --dry-run
          busybox sh deploy/install-hub.sh --dry-run
      - name: PowerShell syntax check
        shell: pwsh
        run: |
          $errs = $null
          [System.Management.Automation.Language.Parser]::ParseFile("$PWD/hub/installer/install.ps1", [ref]$null, [ref]$errs) | Out-Null
          if ($errs.Count -gt 0) {
            $errs | ForEach-Object { Write-Output $_.Message }
            exit 1
          }

  e2e:
    name: End-to-end tests
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
      - uses: actions/setup-go@v7
        with:
          go-version-file: go.mod
      - run: go test -tags e2e -count=1 -timeout 20m ./internal/e2e/

  snapshot:
    name: GoReleaser snapshot
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
        with:
          fetch-depth: 0
      - uses: actions/setup-go@v7
        with:
          go-version-file: go.mod
      - uses: pnpm/action-setup@v6
        with:
          version: 10
      - uses: actions/setup-node@v7
        with:
          node-version: 22
      - name: Build and embed the web panel
        run: sh scripts/embed-web.sh
      - uses: docker/setup-qemu-action@v4
      - uses: docker/setup-buildx-action@v4
      - name: Validate .goreleaser.yaml
        uses: goreleaser/goreleaser-action@v7
        with:
          distribution: goreleaser
          version: "~> v2"
          args: check
      - name: Snapshot build (archives and images, nothing is published)
        uses: goreleaser/goreleaser-action@v7
        with:
          distribution: goreleaser
          version: "~> v2"
          args: release --snapshot --clean --skip=sign
      - name: Check the artifacts
        run: |
          set -eu
          test "$(ls dist/ovp-agent_*.tar.gz dist/ovp-agent_*.zip | wc -l)" -eq 11
          test "$(ls dist/ovp-hub_*.tar.gz dist/ovp-hub_*.zip | wc -l)" -eq 6
          test "$(wc -l < dist/SHA256SUMS)" -eq 17
          for arch in amd64 arm64 armv7 386 riscv64 mipsle mips; do
            ls dist/ovp-agent_*_linux_"$arch".tar.gz
          done
          test "$(tar -tzf dist/ovp-hub_*_linux_amd64.tar.gz | grep -c '^agents/ovp-agent_')" -eq 11
          tar -tzf dist/ovp-hub_*_linux_amd64.tar.gz | grep -qx 'deploy/ovp-hub.service'
```

- [ ] **Step 2: 校验工作流语法**

Run: `go run github.com/rhysd/actionlint/cmd/actionlint@latest .github/workflows/ci.yml`
Expected: 无输出，退出码 0。（`go run pkg@version` 不会修改 `go.mod`，不引入依赖。）

- [ ] **Step 3: 本地预跑能跑的部分**

Run（Linux）:

```bash
go test -count=1 ./proto/openapilint/
shellcheck -s sh hub/installer/install.sh deploy/install-hub.sh scripts/embed-web.sh
CGO_ENABLED=0 GOOS=linux GOARCH=mipsle GOMIPS=softfloat go build -trimpath -ldflags "-s -w" -o /tmp/ovp-agent-mipsle ./agent/cmd/ovp-agent
stat -c %s /tmp/ovp-agent-mipsle
```

Expected: 测试通过；shellcheck 无输出；最后一行的字节数不超过 `8388608`。如果超过，先用 `go tool nm -size -sort size /tmp/ovp-agent-mipsle | head -30`（需去掉 `-s -w` 重新构建）找出体积大户并在本任务内报告，不要放宽 CI 的阈值。

- [ ] **Step 4: 提交并观察 CI**

```bash
git add .github/workflows/ci.yml
git commit -m "ci: cross-compile all targets, QEMU smoke tests, web, OpenAPI, scripts, e2e and snapshot jobs"
```

推送后在 GitHub Actions 页面确认 7 个新 job 全部为绿色。`e2e` job 依赖 Task 20–22；如果按顺序执行到这里时它们还没完成，`go test -tags e2e ./internal/e2e/` 会因为目录不存在而失败——这种情况下先完成 Task 20–22 再推送本提交。

---

### Task 19: release-please 与发布流水线

**Files:**
- Create: `release-please-config.json`
- Create: `.release-please-manifest.json`
- Create: `.github/workflows/release-please.yml`
- Create: `.github/workflows/release.yml`

**Interfaces:**
- Consumes:
  - 机密 `RELEASE_PLEASE_TOKEN`、`OVP_RELEASE_SIGNING_KEY`（Task 2 由维护者创建）
  - Task 1 的 `relsign check`、`relsign verify -in FILE -sig FILE`
  - Task 17 的 `.goreleaser.yaml`、`scripts/embed-web.sh`
- Produces: 发布流程——合并到 `main` → release-please 维护发布 PR 与 `CHANGELOG.md` → 合并发布 PR 时 release-please 创建标签 `vX.Y.Z` 和带更新日志的 GitHub Release → 标签触发 `release.yml` → 构建前端 → GoReleaser 构建压缩包和镜像、生成并签名 `SHA256SUMS`、把全部文件上传到已有的 Release、推送镜像 → 下载已发布的 `SHA256SUMS` 与签名做一次验证。

release-please 事实（已对照 `googleapis/release-please-action` 与 release-please 的配置 schema）：action 最新主版本是 `v5`（相对 v4 的唯一破坏性变更是运行时升到 Node 24）；输入 `token`、`config-file`、`manifest-file`；清单文件首次运行时可以是空对象但必须存在；配置键 `release-type`、`include-component-in-tag`、`include-v-in-tag`、`bump-minor-pre-major`、`initial-version`、`changelog-path`、`packages`。用默认 `GITHUB_TOKEN` 创建的标签和发布不会触发其他工作流，所以必须用个人访问令牌。

- [ ] **Step 1: 写 release-please 配置**

`release-please-config.json`：

```json
{
  "$schema": "https://raw.githubusercontent.com/googleapis/release-please/main/schemas/config.json",
  "release-type": "go",
  "include-component-in-tag": false,
  "include-v-in-tag": true,
  "bump-minor-pre-major": true,
  "initial-version": "0.1.0",
  "changelog-path": "CHANGELOG.md",
  "packages": {
    ".": {}
  }
}
```

`.release-please-manifest.json`：

```json
{}
```

`bump-minor-pre-major` 让 1.0 之前的破坏性变更只升次版本号；`initial-version` 让第一个发布是 `v0.1.0`。

- [ ] **Step 2: 写 `release-please.yml`**

`.github/workflows/release-please.yml`：

```yaml
name: release-please

on:
  push:
    branches:
      - main

permissions:
  contents: write
  issues: write
  pull-requests: write

concurrency:
  group: release-please
  cancel-in-progress: false

jobs:
  release-please:
    runs-on: ubuntu-latest
    steps:
      - uses: googleapis/release-please-action@v5
        with:
          # A personal access token, so that the tag it creates triggers release.yml.
          token: ${{ secrets.RELEASE_PLEASE_TOKEN }}
          config-file: release-please-config.json
          manifest-file: .release-please-manifest.json
```

- [ ] **Step 3: 写 `release.yml`**

`.github/workflows/release.yml`：

```yaml
name: release

on:
  push:
    tags:
      - "v*"

permissions:
  contents: write
  packages: write

concurrency:
  group: release-${{ github.ref }}
  cancel-in-progress: false

jobs:
  release:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
        with:
          fetch-depth: 0

      - uses: actions/setup-go@v7
        with:
          go-version-file: go.mod

      - uses: pnpm/action-setup@v6
        with:
          version: 10

      - uses: actions/setup-node@v7
        with:
          node-version: 22

      - name: Check that the signing key matches the embedded public key
        env:
          OVP_RELEASE_SIGNING_KEY: ${{ secrets.OVP_RELEASE_SIGNING_KEY }}
        run: go run ./internal/ghrelease/cmd/relsign check

      - name: Build and embed the web panel
        run: sh scripts/embed-web.sh

      - uses: docker/setup-qemu-action@v4

      - uses: docker/setup-buildx-action@v4

      - uses: docker/login-action@v4
        with:
          registry: ghcr.io
          username: ${{ github.actor }}
          password: ${{ secrets.GITHUB_TOKEN }}

      # Builds every archive and image, writes SHA256SUMS, signs it with
      # relsign (see "signs" in .goreleaser.yaml), then publishes.
      - name: Build, sign and publish
        uses: goreleaser/goreleaser-action@v7
        with:
          distribution: goreleaser
          version: "~> v2"
          args: release --clean
        env:
          GITHUB_TOKEN: ${{ secrets.GITHUB_TOKEN }}
          OVP_RELEASE_SIGNING_KEY: ${{ secrets.OVP_RELEASE_SIGNING_KEY }}

      - name: Verify the published signature
        env:
          GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}
        run: |
          set -eu
          mkdir published
          gh release download "$GITHUB_REF_NAME" --repo "$GITHUB_REPOSITORY" \
            --pattern SHA256SUMS --pattern SHA256SUMS.sig --dir published
          go run ./internal/ghrelease/cmd/relsign verify -in published/SHA256SUMS -sig published/SHA256SUMS.sig
          test "$(wc -l < published/SHA256SUMS)" -eq 17
```

- [ ] **Step 4: 校验语法**

Run: `go run github.com/rhysd/actionlint/cmd/actionlint@latest .github/workflows/release-please.yml .github/workflows/release.yml`
Expected: 无输出，退出码 0。

Run: `python3 -c "import json;json.load(open('release-please-config.json'));json.load(open('.release-please-manifest.json'));print('ok')"`
Expected: `ok`。

- [ ] **Step 5: 在本地演练签名环节**

用一把临时密钥确认 GoReleaser 的 `signs` 配置确实产出可验证的签名（不使用真实私钥）：

```bash
TMPKEY=$(go run ./internal/ghrelease/cmd/relsign keygen | sed -n 's/^private key.*: //p')
sh scripts/embed-web.sh
OVP_RELEASE_SIGNING_KEY="$TMPKEY" goreleaser release --snapshot --clean --skip=docker
ls -l dist/SHA256SUMS dist/SHA256SUMS.sig
wc -c < dist/SHA256SUMS.sig
```

Expected: 两个文件都存在；`SHA256SUMS.sig` 为 89 字节（88 个 Base64 字符加一个换行）。此时 `relsign verify` 会报 `signature is invalid`，因为临时密钥与内置公钥不匹配——这正说明校验在起作用。

如果 `dist/SHA256SUMS.sig` 没有生成且日志显示 `OVP_RELEASE_SIGNING_KEY is not set`：GoReleaser 没有把进程环境传给签名命令。在 `.goreleaser.yaml` 的 `signs[0]` 下加：

```yaml
    env:
      - OVP_RELEASE_SIGNING_KEY={{ .Env.OVP_RELEASE_SIGNING_KEY }}
```

并在 `ci.yml` 的快照步骤保留 `--skip=sign`（跳过签名时该模板不会被求值）。

- [ ] **Step 6: 提交**

```bash
git add release-please-config.json .release-please-manifest.json .github/workflows/release-please.yml .github/workflows/release.yml
git commit -m "ci: add release-please and the signed release pipeline"
```

- [ ] **Step 7: 首次发布时的核对清单（维护者）**

第一次合并 release-please 的发布 PR 后，在 Actions 页面看 `release` 工作流跑完，然后核对：

1. Release 页面有 17 个压缩包、`SHA256SUMS`、`SHA256SUMS.sig`，正文是 release-please 生成的更新日志。
2. `docker pull ghcr.io/tsix2019/omniviewplus-hub:<version>` 成功；`docker run --rm ghcr.io/tsix2019/omniviewplus-hub:<version> version` 打印正确版本和联系邮箱。两个镜像包在 GitHub 的 Packages 设置里改为 Public（首次推送默认是私有）。
3. 在一台装有上一版本的机器上运行 `ovp-hub update --check`，能看到新版本。
4. 把下载下来的任一压缩包改动一个字节后放到本地镜像地址，用 `--github-mirror` 指过去运行 `ovp-agent update`，应报 `SHA-256 mismatch` 并拒绝（验收标准 13）。

已知的时间窗：release-please 创建 Release 到 GoReleaser 传完文件之间有几分钟，期间 `releases/latest` 已指向新版本但还没有附件。此时服务端的更新检查会记录新版本号（正确），而 `update` 命令和安装脚本的 GitHub 回退会因找不到文件而失败并提示稍后重试（可接受，不会装上未经校验的东西）。

---

### Task 20: 端到端测试框架，以及登记与上报

**Files:**
- Create: `internal/e2e/doc.go`
- Create: `internal/e2e/harness_test.go`
- Create: `internal/e2e/enroll_report_test.go`

**Interfaces:**
- Consumes:
  - 可执行程序 `ovp-hub serve`（环境变量 `OVP_LISTEN`、`OVP_DATA_DIR`、`OVP_PUBLIC_URL`、`OVP_REPORT_INTERVAL`、`OVP_UPDATE_CHECK`、`OVP_BACKUP_INTERVAL`、`OVP_LOG_LEVEL`）与 `ovp-agent run`、`ovp-agent version`（环境变量 `OVP_HUB`、`OVP_ENROLL_TOKEN`、`OVP_STATE_DIR`、`OVP_NAME`、`OVP_LOG_LEVEL`）
  - 构建标签 `nowebui`；`-ldflags "-X github.com/tsix2019/omniviewplus/proto/meta.Version=<v>"`
  - REST：`GET /healthz`、`POST /api/v1/setup`、`POST /api/v1/auth/login`、`POST /api/v1/enroll-tokens`、`GET /api/v1/stream?topics=`、`POST /api/v1/devices/{id}/upgrade`（Task 10）
  - 数据库表结构（规格 8.3，定死）：`devices(id, agent_version, last_seen)`、`series(id, device_id, metric, label)`、`samples_raw(series_id, ts, value)`
  - `selfupdate.ExitRestart`（10）、`selfupdate.ExitRolledBack`（11）
  - `update.AgentFileName(version, goos, arch string) string`、`ghrelease.ArchName(goarch string) string`
  - 状态文件 `<state_dir>/state.json`（规格 7.5）
- Produces（同一包内，Task 21、22 使用）：

```go
const reportInterval = 5 * time.Second
var bins struct{ hub, agentV1, agentV2, agentV3 string }   // built once in TestMain: hub 0.0.1, agents 0.0.1 / 0.0.2 / 0.0.3

func waitFor(t *testing.T, timeout time.Duration, what string, cond func() bool)

type deviceRow struct{ ID int64; AgentVersion string; LastSeen int64 }

func NewHub(t *testing.T) *Hub            // not started yet
func (h *Hub) BundleAgent(version, src string)   // place an agent binary in <exe dir>/agents/ (before Start)
func (h *Hub) Start()                     // start "ovp-hub serve" and wait for /healthz
func (h *Hub) Kill()
func (h *Hub) Setup()                     // create the admin and sign in
func (h *Hub) EnrollToken() string
func (h *Hub) Upgrade(deviceID int64, version string)
func (h *Hub) OpenStream(ctx context.Context, topics string) <-chan struct{}  // closed when the stream ends
func (h *Hub) devices() []deviceRow
func (h *Hub) sampleTimes(deviceID int64, metric string) []int64   // ascending Unix ms

func NewAgent(t *testing.T, hub *Hub, src, enrollToken string) *Agent   // not started yet
func (a *Agent) Start()                   // run under a tiny supervisor that restarts on exit codes 10 and 11
func (a *Agent) Stop()
func (a *Agent) Version() string          // output of "<binary> version"
func (a *Agent) SetBeforeRestart(fn func(code int))
// a.Exits (chan int) receives the exit code of every run that ended by itself.
// a.StateDir and a.exe() locate the state directory and the binary.

func startPair(t *testing.T) (*Hub, *Agent, deviceRow)   // hub + enrolled agent 0.0.1 with its first sample stored
```

设计说明：
- 测试进程充当「服务管理器」：采集端以退出码 10 或 11 退出时立即重启它，其他退出码不重启。
- 断言一律直接只读打开服务端的 SQLite 文件做查询。原因：其他计划的 REST 响应结构不在本计划可见范围内，而表结构是规格定死的。数据库文件是 `<data_dir>/ovp.db`（规格 19.2）。
- 等待一律用 `waitFor` 带截止时间轮询；没有固定时长的 `sleep`。
- 请求体取自计划 4 的 `proto/openapi.yaml`：`POST /api/v1/setup` 是 `SetupRequest` `{username, password, locale?}`（密码至少 10 个字符），返回 `201` 并带会话 Cookie；`POST /api/v1/auth/login` 是 `LoginRequest` `{username, password, totp?}`；`POST /api/v1/enroll-tokens`（operator）是 `CreateEnrollTokenRequest` `{name, group?, expires_at?, max_uses?}`，返回 `201` + `EnrollTokenCreated` `{enroll_token, token, install}`，明文令牌在 `token` 字段。
- 未初始化时除 `/api/v1/setup` 外的全部 `/api/v1` 路由返回 `409 setup_required`（规格 19.3），所以 `Hub.Setup()` 必须在任何其他接口调用之前执行；`startPair` 和升级测试都是这个顺序。`/healthz`、`/ws/agent`、`/dl/` 不受这个闸门影响。
- CSRF：Cookie 会话下的变更请求必须带 `Content-Type: application/json`（没有请求体时也一样）；`Hub.post` 总是带这个头和 `Origin`。
- 两个二进制都用 `-tags nowebui` 构建（没有前端产物时 `hub/cmd/ovp-hub` 只有带这个标签才能编译）。测试包自身不导入 `hub/webui`，所以 `go test` 命令行只需要 `-tags e2e`。
- 整个包在构建标签 `e2e` 之后，`go test ./...` 不会运行它；CI 的 `e2e` job（Task 18）单独运行。

- [ ] **Step 1: 写包说明文件**

`internal/e2e/doc.go`：

```go
// Package e2e holds end-to-end tests that build and start real ovp-hub and
// ovp-agent processes. They are behind the "e2e" build tag:
//
//	go test -tags e2e -count=1 -timeout 20m ./internal/e2e/
//
// Use -short to skip the tests that need more than a minute.
package e2e
```

- [ ] **Step 2: 写测试框架**

`internal/e2e/harness_test.go`：

```go
//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/tsix2019/omniviewplus/hub/update"
	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/selfupdate"
)

// Request bodies defined by proto/openapi.yaml (written by the API plan).
const (
	setupBody       = `{"username":"admin","password":"e2e-correct-horse-battery"}`
	loginBody       = `{"username":"admin","password":"e2e-correct-horse-battery"}`
	enrollTokenBody = `{"name":"e2e"}`
)

const (
	metaVersionVar = "github.com/tsix2019/omniviewplus/proto/meta.Version"
	reportInterval = 5 * time.Second // the smallest OVP_REPORT_INTERVAL the hub accepts
)

// Binaries built once for the whole package.
var bins struct{ hub, agentV1, agentV2, agentV3 string }

func TestMain(m *testing.M) {
	os.Exit(buildAndRun(m))
}

func buildAndRun(m *testing.M) int {
	dir, err := os.MkdirTemp("", "ovp-e2e-bin-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e:", err)
		return 1
	}
	defer os.RemoveAll(dir)
	root, err := repoRoot()
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e:", err)
		return 1
	}
	for _, b := range []struct {
		out           *string
		name, pkg, ver string
	}{
		{&bins.hub, "ovp-hub", "./hub/cmd/ovp-hub", "0.0.1"},
		{&bins.agentV1, "ovp-agent-0.0.1", "./agent/cmd/ovp-agent", "0.0.1"},
		{&bins.agentV2, "ovp-agent-0.0.2", "./agent/cmd/ovp-agent", "0.0.2"},
		{&bins.agentV3, "ovp-agent-0.0.3", "./agent/cmd/ovp-agent", "0.0.3"},
	} {
		*b.out = filepath.Join(dir, exeName(b.name))
		cmd := exec.Command("go", "build", "-tags", "nowebui", "-ldflags", "-X "+metaVersionVar+"="+b.ver, "-o", *b.out, b.pkg)
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			fmt.Fprintf(os.Stderr, "e2e: build %s: %v\n%s", b.name, err, out)
			return 1
		}
	}
	return m.Run()
}

func repoRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("go.mod not found above the test directory")
		}
		dir = parent
	}
}

func exeName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

// waitFor polls cond until it holds or the deadline passes.
func waitFor(t *testing.T, timeout time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out after %s waiting for %s", timeout, what)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// logBuffer collects process output from several goroutines.
type logBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// cleanEnv is the test's environment without any OVP_* variable, plus extra.
func cleanEnv(extra ...string) []string {
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "OVP_") {
			env = append(env, kv)
		}
	}
	return append(env, extra...)
}

func copyFile(t *testing.T, src, dst string) {
	t.Helper()
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, data, 0o755); err != nil {
		t.Fatal(err)
	}
}

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().String()
}

// ---------------------------------------------------------------- hub ----

type Hub struct {
	t       *testing.T
	Dir     string // holds the ovp-hub binary and its agents/ directory
	DataDir string
	Addr    string
	URL     string

	client *http.Client // keeps the admin session cookie
	cmd    *exec.Cmd
	log    *logBuffer
	dbOnce sync.Once
	dbConn *sql.DB
}

func NewHub(t *testing.T) *Hub {
	t.Helper()
	dir := t.TempDir()
	h := &Hub{t: t, Dir: dir, DataDir: filepath.Join(dir, "data"), Addr: freeAddr(t), log: &logBuffer{}}
	h.URL = "http://" + h.Addr
	copyFile(t, bins.hub, h.exe())
	jar, _ := cookiejar.New(nil)
	h.client = &http.Client{Jar: jar, Timeout: 15 * time.Second}
	t.Cleanup(func() {
		h.Kill()
		if h.dbConn != nil {
			h.dbConn.Close()
		}
		if t.Failed() {
			t.Logf("---- hub log ----\n%s", h.log.String())
		}
	})
	return h
}

func (h *Hub) exe() string { return filepath.Join(h.Dir, exeName("ovp-hub")) }

// BundleAgent places an agent binary where the hub imports bundled agents
// from at start-up. Call it before Start.
func (h *Hub) BundleAgent(version, src string) {
	h.t.Helper()
	name := update.AgentFileName(version, runtime.GOOS, ghrelease.ArchName(runtime.GOARCH))
	copyFile(h.t, src, filepath.Join(h.Dir, "agents", name))
}

func (h *Hub) Start() {
	h.t.Helper()
	cmd := exec.Command(h.exe(), "serve")
	cmd.Env = cleanEnv(
		"OVP_LISTEN="+h.Addr,
		"OVP_DATA_DIR="+h.DataDir,
		"OVP_PUBLIC_URL="+h.URL,
		"OVP_REPORT_INTERVAL=5s",
		"OVP_UPDATE_CHECK=false", // e2e tests never contact GitHub
		"OVP_BACKUP_INTERVAL=0",
		"OVP_LOG_LEVEL=debug",
	)
	cmd.Stdout, cmd.Stderr = h.log, h.log
	if err := cmd.Start(); err != nil {
		h.t.Fatalf("start hub: %v", err)
	}
	h.cmd = cmd
	probe := &http.Client{Timeout: 2 * time.Second}
	waitFor(h.t, 30*time.Second, "the hub to answer /healthz", func() bool {
		resp, err := probe.Get(h.URL + "/healthz")
		if err != nil {
			return false
		}
		resp.Body.Close()
		return resp.StatusCode == http.StatusOK
	})
}

// Kill stops the hub abruptly, like a crash or power loss.
func (h *Hub) Kill() {
	if h.cmd == nil {
		return
	}
	h.cmd.Process.Kill()
	h.cmd.Wait()
	h.cmd = nil
}

// post sends a JSON POST the way the web panel does.
func (h *Hub) post(path, body string) (int, []byte) {
	h.t.Helper()
	req, err := http.NewRequest(http.MethodPost, h.URL+path, strings.NewReader(body))
	if err != nil {
		h.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", h.URL)
	resp, err := h.client.Do(req)
	if err != nil {
		h.t.Fatalf("POST %s: %v", path, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

// Setup creates the administrator and signs in.
func (h *Hub) Setup() {
	h.t.Helper()
	if code, body := h.post("/api/v1/setup", setupBody); code/100 != 2 {
		h.t.Fatalf("setup: %d %s", code, body)
	}
	if code, body := h.post("/api/v1/auth/login", loginBody); code/100 != 2 {
		h.t.Fatalf("login: %d %s", code, body)
	}
}

// Same value as ingest.PrefixEnroll; repeated here so the black-box tests do
// not link the hub's ingest package.
const ingestPrefixEnroll = "ovp_enr_"

// EnrollToken creates an enrollment token and returns its plaintext.
func (h *Hub) EnrollToken() string {
	h.t.Helper()
	code, body := h.post("/api/v1/enroll-tokens", enrollTokenBody)
	if code/100 != 2 {
		h.t.Fatalf("create enroll token: %d %s", code, body)
	}
	// EnrollTokenCreated: {enroll_token, token, install}; the plaintext is in "token".
	var created struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(body, &created); err != nil || !strings.HasPrefix(created.Token, ingestPrefixEnroll) {
		h.t.Fatalf("no enrollment token in the response: %v: %s", err, body)
	}
	return created.Token
}

// Upgrade asks the hub to push an agent upgrade and expects it to be accepted.
func (h *Hub) Upgrade(deviceID int64, version string) {
	h.t.Helper()
	code, body := h.post(fmt.Sprintf("/api/v1/devices/%d/upgrade", deviceID), `{"version":"`+version+`"}`)
	if code != http.StatusAccepted {
		h.t.Fatalf("upgrade to %s: %d %s", version, code, body)
	}
}

// OpenStream subscribes to the SSE stream as the admin and keeps reading
// until ctx is cancelled. The returned channel is closed when it ends.
func (h *Hub) OpenStream(ctx context.Context, topics string) <-chan struct{} {
	h.t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.URL+"/api/v1/stream?topics="+topics, nil)
	if err != nil {
		h.t.Fatal(err)
	}
	req.Header.Set("Accept", "text/event-stream")
	streaming := &http.Client{Jar: h.client.Jar} // no timeout: the response never ends
	resp, err := streaming.Do(req)
	if err != nil {
		h.t.Fatalf("open stream: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		h.t.Fatalf("open stream: status %d", resp.StatusCode)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer resp.Body.Close()
		io.Copy(io.Discard, resp.Body)
	}()
	return done
}

// db opens the hub's SQLite file read-only. The schema is fixed by the spec.
func (h *Hub) db() *sql.DB {
	h.t.Helper()
	h.dbOnce.Do(func() {
		path := filepath.Join(h.DataDir, "ovp.db") // spec 19.2: config.DBPath()
		if _, err := os.Stat(path); err != nil {
			h.t.Fatalf("hub database: %v", err)
		}
		conn, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?mode=ro&_pragma=busy_timeout(5000)")
		if err != nil {
			h.t.Fatal(err)
		}
		h.dbConn = conn
	})
	return h.dbConn
}

type deviceRow struct {
	ID           int64
	AgentVersion string
	LastSeen     int64
}

// devices returns all device rows; nil if the query fails (callers poll).
func (h *Hub) devices() []deviceRow {
	rows, err := h.db().Query(`SELECT id, agent_version, last_seen FROM devices ORDER BY id`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []deviceRow
	for rows.Next() {
		var d deviceRow
		if err := rows.Scan(&d.ID, &d.AgentVersion, &d.LastSeen); err != nil {
			return nil
		}
		out = append(out, d)
	}
	return out
}

// sampleTimes returns the stored timestamps (Unix ms, ascending) of one
// unlabelled metric of a device.
func (h *Hub) sampleTimes(deviceID int64, metric string) []int64 {
	rows, err := h.db().Query(`
		SELECT r.ts FROM samples_raw r
		JOIN series s ON s.id = r.series_id
		WHERE s.device_id = ? AND s.metric = ? AND s.label = ''
		ORDER BY r.ts`, deviceID, metric)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var ts int64
		if err := rows.Scan(&ts); err != nil {
			return nil
		}
		out = append(out, ts)
	}
	return out
}

// -------------------------------------------------------------- agent ----

type Agent struct {
	t        *testing.T
	Dir      string
	StateDir string
	Exits    chan int // exit code of every run that ended by itself

	env []string
	log *logBuffer

	mu            sync.Mutex
	cmd           *exec.Cmd
	stopped       bool
	done          chan struct{}
	beforeRestart func(code int)
}

func NewAgent(t *testing.T, hub *Hub, src, enrollToken string) *Agent {
	t.Helper()
	dir := t.TempDir()
	a := &Agent{t: t, Dir: dir, StateDir: filepath.Join(dir, "state"), Exits: make(chan int, 16), log: &logBuffer{}}
	copyFile(t, src, a.exe())
	a.env = cleanEnv(
		"OVP_HUB="+hub.URL,
		"OVP_ENROLL_TOKEN="+enrollToken,
		"OVP_STATE_DIR="+a.StateDir,
		"OVP_NAME=e2e-device",
		"OVP_LOG_LEVEL=debug",
	)
	t.Cleanup(func() {
		a.Stop()
		if t.Failed() {
			t.Logf("---- agent log ----\n%s", a.log.String())
		}
	})
	return a
}

func (a *Agent) exe() string { return filepath.Join(a.Dir, exeName("ovp-agent")) }

// SetBeforeRestart installs a hook that runs after the agent exited with a
// restart code (10 or 11) and before the supervisor starts it again.
func (a *Agent) SetBeforeRestart(fn func(code int)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.beforeRestart = fn
}

// Start runs "ovp-agent run" under a minimal service manager: exit codes 10
// (restart after upgrade) and 11 (rolled back) lead to an immediate restart.
func (a *Agent) Start() {
	a.t.Helper()
	a.mu.Lock()
	a.stopped = false
	a.done = make(chan struct{})
	done := a.done
	a.mu.Unlock()
	started := make(chan error, 1)
	go a.supervise(done, started)
	if err := <-started; err != nil {
		a.t.Fatalf("start agent: %v", err)
	}
}

func (a *Agent) supervise(done chan struct{}, started chan<- error) {
	defer close(done)
	first := true
	for {
		cmd := exec.Command(a.exe(), "run")
		cmd.Env = a.env
		cmd.Stdout, cmd.Stderr = a.log, a.log

		a.mu.Lock()
		if a.stopped {
			a.mu.Unlock()
			if first {
				started <- nil
			}
			return
		}
		err := cmd.Start()
		if err == nil {
			a.cmd = cmd
		}
		a.mu.Unlock()
		if first {
			started <- err
			first = false
		}
		if err != nil {
			fmt.Fprintf(a.log, "supervisor: could not start the agent: %v\n", err)
			return
		}

		cmd.Wait()
		code := cmd.ProcessState.ExitCode()
		a.mu.Lock()
		a.cmd = nil
		stopped, hook := a.stopped, a.beforeRestart
		a.mu.Unlock()
		if stopped {
			return
		}
		fmt.Fprintf(a.log, "supervisor: agent exited with code %d\n", code)
		select {
		case a.Exits <- code:
		default:
		}
		if code != selfupdate.ExitRestart && code != selfupdate.ExitRolledBack {
			return
		}
		if hook != nil {
			hook(code)
		}
	}
}

func (a *Agent) Stop() {
	a.mu.Lock()
	a.stopped = true
	cmd, done := a.cmd, a.done
	a.mu.Unlock()
	if cmd != nil {
		cmd.Process.Kill()
	}
	if done != nil {
		<-done
	}
}

// Version returns the output of "<agent binary> version".
func (a *Agent) Version() string {
	a.t.Helper()
	out, err := exec.Command(a.exe(), "version").CombinedOutput()
	if err != nil {
		a.t.Fatalf("agent version: %v\n%s", err, out)
	}
	return string(out)
}

// startPair starts a hub and an agent 0.0.1 enrolled with a fresh token, and
// waits until the device has its first stored sample.
func startPair(t *testing.T) (*Hub, *Agent, deviceRow) {
	t.Helper()
	hub := NewHub(t)
	hub.Start()
	hub.Setup()
	agent := NewAgent(t, hub, bins.agentV1, hub.EnrollToken())
	agent.Start()

	var dev deviceRow
	waitFor(t, 60*time.Second, "the agent to enroll", func() bool {
		ds := hub.devices()
		if len(ds) != 1 || ds[0].LastSeen == 0 {
			return false
		}
		dev = ds[0]
		return true
	})
	waitFor(t, 60*time.Second, "the first stored sample", func() bool {
		return len(hub.sampleTimes(dev.ID, "mem.usage")) >= 1
	})
	return hub, agent, dev
}
```

- [ ] **Step 3: 写登记与上报测试**

`internal/e2e/enroll_report_test.go`：

```go
//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Enrollment with a shared token, regular reporting, and re-running the same
// install on the same machine (acceptance criteria 1 and 2).
func TestEnrollReportAndReEnroll(t *testing.T) {
	t.Parallel()
	hub, agent, dev := startPair(t)

	if dev.AgentVersion != "0.0.1" {
		t.Errorf("devices.agent_version = %q, want 0.0.1", dev.AgentVersion)
	}
	waitFor(t, 60*time.Second, "regular reports", func() bool {
		return len(hub.sampleTimes(dev.ID, "mem.usage")) >= 3
	})
	ts := hub.sampleTimes(dev.ID, "mem.usage")
	for i := 1; i < len(ts); i++ {
		if gap := time.Duration(ts[i]-ts[i-1]) * time.Millisecond; gap < reportInterval/2 || gap > 2*reportInterval {
			t.Errorf("gap between reports %d and %d is %s, want about %s", i-1, i, gap, reportInterval)
		}
	}

	// The hub issued a device token and the agent saved it.
	statePath := filepath.Join(agent.StateDir, "state.json")
	state, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatalf("state file: %v", err)
	}
	if !strings.Contains(string(state), `"ovp_dev_`) || !strings.Contains(string(state), hub.URL) {
		t.Errorf("state.json should hold the issued device token and the hub address: %s", state)
	}

	// Same machine, same enrollment token, token lost: it must come back as
	// the same device (matched by fingerprint), not as a duplicate.
	agent.Stop()
	if err := os.Remove(statePath); err != nil {
		t.Fatal(err)
	}
	before := hub.devices()[0].LastSeen
	agent.Start()
	waitFor(t, 60*time.Second, "the re-enrolled agent to report", func() bool {
		ds := hub.devices()
		return len(ds) >= 1 && ds[0].LastSeen > before
	})
	if ds := hub.devices(); len(ds) != 1 || ds[0].ID != dev.ID {
		t.Fatalf("re-enrolling on the same machine produced %d device rows: %+v", len(ds), ds)
	}
	if state, err := os.ReadFile(statePath); err != nil || !strings.Contains(string(state), `"ovp_dev_`) {
		t.Errorf("a new device token should have been issued and saved: %s, %v", state, err)
	}
}
```

- [ ] **Step 4: 运行测试**

这是对已完成功能的端到端验证，没有「先失败」的阶段；第一次运行就应通过。如果失败，失败本身就是发现的缺陷——按日志定位到对应计划的代码去修，不要放宽断言。

Run: `go test -tags e2e -count=1 -timeout 10m -run TestEnrollReportAndReEnroll -v ./internal/e2e/`
Expected: `--- PASS: TestEnrollReportAndReEnroll`，耗时约 20–40 秒。

Run: `go vet -tags e2e ./internal/e2e/ && go vet ./internal/e2e/`
Expected: 两条都无输出（带标签和不带标签都能通过）。

排障提示：
- `setup: 4xx` / `login: 4xx` / `create enroll token: 4xx`：请求体字段与 `proto/openapi.yaml` 不符，改文件顶部的三个常量。
- 重新登记后出现两行设备：先确认本机 `/etc/machine-id`（或 macOS 的 `IOPlatformUUID`）可读；若机器标识是退而求其次存放在状态目录里的随机值，它不应放在 `state.json` 里（规格 7.6 说的是「在状态目录生成并保存一个随机值」，是独立文件）。

- [ ] **Step 5: 提交**

```bash
git add internal/e2e
git commit -m "test(e2e): add the process-level harness and the enrollment and reporting test"
```

---

### Task 21: 端到端：断线补传与自适应上报

**Files:**
- Create: `internal/e2e/backfill_test.go`
- Create: `internal/e2e/adaptive_test.go`

**Interfaces:**
- Consumes（Task 20，同一包）：
  - `const reportInterval = 5 * time.Second`
  - `func startPair(t *testing.T) (*Hub, *Agent, deviceRow)`
  - `func waitFor(t *testing.T, timeout time.Duration, what string, cond func() bool)`
  - `func (h *Hub) Kill()`、`func (h *Hub) Start()`
  - `func (h *Hub) OpenStream(ctx context.Context, topics string) <-chan struct{}`
  - `func (h *Hub) sampleTimes(deviceID int64, metric string) []int64`
  - `deviceRow{ID int64; AgentVersion string; LastSeen int64}`
- Produces: 测试 `TestBackfillAfterHubOutage`、`TestAdaptiveRateWhileWatching`（都在 `-short` 下跳过）。

依据的规格行为：
- 6.2 第 5–7 条：断开后指数退避重连（1、2、4…最大 60 秒）；断线期间的 `Report` 进内存队列，重连后按时间顺序补发并带正确的 `age_ms`；服务端入库时间 = 收到时间 − `age_ms`。
- 6.2 第 8 条与第 12 节：有 `device:<id>` 订阅者时服务端每 60 秒发一次 `SetRate{1, 90}`；订阅结束后不再发送，采集端在 `ttl_sec` 到期后恢复基础间隔。
- 验收标准 5（断网后历史曲线无缺口）与 7（打开详情页时每秒更新；关闭后 2 分钟内恢复）。

- [ ] **Step 1: 写断线补传测试**

`internal/e2e/backfill_test.go`：

```go
//go:build e2e

package e2e

import (
	"testing"
	"time"
)

// The hub disappears for six report intervals. Reports collected meanwhile
// must be buffered by the agent and stored with their original timestamps
// once the hub is back (acceptance criterion 5).
func TestBackfillAfterHubOutage(t *testing.T) {
	if testing.Short() {
		t.Skip("takes about a minute")
	}
	t.Parallel()
	hub, _, dev := startPair(t)
	waitFor(t, 60*time.Second, "two reports before the outage", func() bool {
		return len(hub.sampleTimes(dev.ID, "mem.usage")) >= 2
	})

	const outage = 6 * reportInterval
	hub.Kill()
	down := time.Now()
	waitFor(t, outage+10*time.Second, "the outage to last six report intervals", func() bool {
		return time.Since(down) >= outage
	})
	up := time.Now()
	hub.Start()

	// Samples timestamped well inside the outage can only come from the buffer.
	lo := down.Add(reportInterval).UnixMilli()
	hi := up.Add(-reportInterval).UnixMilli()
	waitFor(t, 2*time.Minute, "buffered reports to be stored with their original timestamps", func() bool {
		n := 0
		for _, ts := range hub.sampleTimes(dev.ID, "mem.usage") {
			if ts > lo && ts < hi {
				n++
			}
		}
		return n >= 2
	})
	waitFor(t, time.Minute, "live reporting to resume", func() bool {
		ts := hub.sampleTimes(dev.ID, "mem.usage")
		return len(ts) > 0 && ts[len(ts)-1] > up.UnixMilli()
	})

	// No hole in the curve. The reports in flight when the hub was killed may
	// be lost, so allow up to 3.5 intervals; without backfill the hole would
	// be the whole outage (6 intervals) plus the reconnect delay.
	maxGap := (7 * reportInterval / 2).Milliseconds()
	ts := hub.sampleTimes(dev.ID, "mem.usage")
	for i := 1; i < len(ts); i++ {
		if gap := ts[i] - ts[i-1]; gap > maxGap {
			t.Errorf("gap of %d ms between samples at %d and %d; the outage left a hole in the history", gap, ts[i-1], ts[i])
		}
	}
}
```

- [ ] **Step 2: 写自适应上报测试**

`internal/e2e/adaptive_test.go`：

```go
//go:build e2e

package e2e

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// hasFastRun reports whether ts contains n consecutive samples newer than
// since whose spacing never exceeds maxGapMS.
func hasFastRun(ts []int64, since int64, n int, maxGapMS int64) bool {
	run := 1
	for i := 1; i < len(ts); i++ {
		if ts[i-1] > since && ts[i]-ts[i-1] <= maxGapMS {
			run++
			if run >= n {
				return true
			}
		} else {
			run = 1
		}
	}
	return false
}

// While someone watches a device's live stream the agent reports every
// second; after they leave it returns to the base interval within two
// minutes (acceptance criterion 7).
func TestAdaptiveRateWhileWatching(t *testing.T) {
	if testing.Short() {
		t.Skip("takes up to four minutes")
	}
	t.Parallel()
	hub, _, dev := startPair(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	watchStart := time.Now().UnixMilli()
	streamEnded := hub.OpenStream(ctx, fmt.Sprintf("device:%d", dev.ID))

	waitFor(t, 100*time.Second, "one-second reporting while the stream is open", func() bool {
		return hasFastRun(hub.sampleTimes(dev.ID, "mem.usage"), watchStart, 5, 2000)
	})

	cancel()
	select {
	case <-streamEnded:
	case <-time.After(10 * time.Second):
		t.Fatal("the stream did not end after cancelling the request")
	}
	closed := time.Now().UnixMilli()

	// The last SetRate{1, 90} may have been sent just before the viewer left,
	// so the fast rate can persist for up to 90 seconds.
	waitFor(t, 150*time.Second, "reporting to return to the base interval", func() bool {
		ts := hub.sampleTimes(dev.ID, "mem.usage")
		n := len(ts)
		return n >= 2 && ts[n-1] > closed && ts[n-1]-ts[n-2] >= (reportInterval-time.Second).Milliseconds()
	})
}
```

- [ ] **Step 3: 运行测试**

同 Task 20：这些是对已完成功能的验证，第一次运行就应通过；失败即缺陷，到对应计划的代码里修。

Run: `go test -tags e2e -count=1 -timeout 15m -run "TestBackfillAfterHubOutage|TestAdaptiveRateWhileWatching" -v ./internal/e2e/`
Expected: 两个测试都 `--- PASS`；`TestBackfillAfterHubOutage` 约 60–90 秒，`TestAdaptiveRateWhileWatching` 约 2–4 分钟（两者并行）。

Run: `go test -tags e2e -count=1 -short -v ./internal/e2e/`
Expected: 上面两个测试显示 `--- SKIP`，`TestEnrollReportAndReEnroll` 通过。

排障提示：
- 补传测试在「buffered reports」处超时：看采集端日志里重连后的发送记录。要么队列没有补发（`agent/transport`），要么服务端没有按 `age_ms` 回推入库时间（`hub/ingest`）——后一种情况下样本存在但时间戳都挤在恢复时刻之后。
- 自适应测试在第一个等待处超时：确认 `GET /api/v1/stream?topics=device:<id>` 返回 200，并且订阅建立时会**立即**发一次 `SetRate`，之后每 60 秒一次（规格 19.3）。

- [ ] **Step 4: 提交**

```bash
git add internal/e2e
git commit -m "test(e2e): cover backfill after an outage and adaptive reporting"
```

---

### Task 22: 端到端：采集端升级与回滚

**Files:**
- Create: `internal/e2e/upgrade_test.go`

**Interfaces:**
- Consumes（Task 20，同一包）：
  - `var bins struct{ hub, agentV1, agentV2, agentV3 string }`
  - `func NewHub(t *testing.T) *Hub`、`(*Hub).BundleAgent(version, src string)`、`Start()`、`Kill()`、`Setup()`、`EnrollToken() string`、`Upgrade(deviceID int64, version string)`、`devices() []deviceRow`
  - `func NewAgent(t *testing.T, hub *Hub, src, enrollToken string) *Agent`、`(*Agent).Start()`、`Version() string`、`SetBeforeRestart(fn func(code int))`、`exe() string`、字段 `Exits chan int`
  - `func waitFor(t *testing.T, timeout time.Duration, what string, cond func() bool)`
  - `selfupdate.ExitRestart`（10）、`selfupdate.ExitRolledBack`（11）
- Produces: 测试 `TestAgentUpgradeAndRollback`（`-short` 下跳过）。

依据的规格行为（7.8）：收到 `Upgrade` → 下载到同目录临时文件，校验大小与 SHA-256 → 试运行 `新文件 version` → 当前文件改名 `.bak`、新文件原子就位 → 以退出码 10 退出 → 新进程 60 秒内收到 `Welcome` 则删除 `.bak`，否则恢复 `.bak` 并以退出码 11 退出。

测试做法：
- 服务端版本 0.0.1，可执行文件旁的 `agents/` 里放 0.0.2 和 0.0.3 的采集端（服务端启动时导入，经 `/dl/` 提供）。
- 第一段：推送 0.0.2，采集端升级、重启、重新连上，`devices.agent_version` 变为 `0.0.2`，`.bak` 被删除。
- 第二段：推送 0.0.3；在采集端以退出码 10 退出、尚未重启的那一刻把服务端杀掉。新版本连不上服务端，60 秒后应自行恢复旧文件并以 11 退出；测试重启服务端后，采集端应以 0.0.2 的身份重新上线。
- 备份文件是 `<可执行文件路径>.bak`（`internal/selfupdate` 的约定）。
- `Upgrade.url` 在本测试里是绝对地址（设置了 `OVP_PUBLIC_URL`）。采集端要求该地址在服务端主机的 `/dl/` 之下且文件不超过 64 MiB；相对地址按 `OVP_HUB` 解析。

- [ ] **Step 1: 写测试**

`internal/e2e/upgrade_test.go`：

```go
//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/selfupdate"
)

func bakGone(a *Agent) bool {
	bakPath := a.exe() + ".bak"
	_, err := os.Stat(bakPath)
	return os.IsNotExist(err)
}

// waitForExit waits until the agent exits by itself with the given code,
// discarding other exit codes seen on the way.
func waitForExit(t *testing.T, a *Agent, timeout time.Duration, want int) {
	t.Helper()
	waitFor(t, timeout, fmt.Sprintf("the agent to exit with code %d", want), func() bool {
		select {
		case code := <-a.Exits:
			return code == want
		default:
			return false
		}
	})
}

// A pushed upgrade replaces the agent and is confirmed once it reconnects; an
// upgrade that cannot reach the hub rolls itself back (spec 7.8).
func TestAgentUpgradeAndRollback(t *testing.T) {
	if testing.Short() {
		t.Skip("takes about three minutes: a rollback needs the agent's 60 second confirmation timeout")
	}
	t.Parallel()

	hub := NewHub(t)
	hub.BundleAgent("0.0.2", bins.agentV2)
	hub.BundleAgent("0.0.3", bins.agentV3)
	hub.Start()
	hub.Setup()
	agent := NewAgent(t, hub, bins.agentV1, hub.EnrollToken())
	agent.Start()

	var dev deviceRow
	waitFor(t, 60*time.Second, "agent 0.0.1 to enroll", func() bool {
		ds := hub.devices()
		if len(ds) != 1 || ds[0].AgentVersion != "0.0.1" || ds[0].LastSeen == 0 {
			return false
		}
		dev = ds[0]
		return true
	})

	// ---- 0.0.1 -> 0.0.2: upgrade succeeds and is confirmed ----
	hub.Upgrade(dev.ID, "0.0.2")
	waitForExit(t, agent, 60*time.Second, selfupdate.ExitRestart)
	waitFor(t, 90*time.Second, "the agent to reconnect as 0.0.2", func() bool {
		ds := hub.devices()
		return len(ds) == 1 && ds[0].AgentVersion == "0.0.2"
	})
	waitFor(t, 30*time.Second, "the .bak file to be removed after the upgrade is confirmed", func() bool {
		return bakGone(agent)
	})
	if v := agent.Version(); !strings.Contains(v, "0.0.2") {
		t.Fatalf("binary on disk after upgrade reports: %s", v)
	}

	// ---- 0.0.2 -> 0.0.3 while the hub goes away: the agent rolls back ----
	hubKilled := make(chan struct{})
	agent.SetBeforeRestart(func(code int) {
		if code == selfupdate.ExitRestart {
			hub.Kill() // the new binary will never get a Welcome
			close(hubKilled)
		}
	})
	hub.Upgrade(dev.ID, "0.0.3")
	select {
	case <-hubKilled:
	case <-time.After(60 * time.Second):
		t.Fatal("the agent did not exit with code 10 after being told to upgrade to 0.0.3")
	}
	if v := agent.Version(); !strings.Contains(v, "0.0.3") {
		t.Fatalf("binary on disk during the trial period reports: %s", v)
	}

	// Exits holds the 10 from this upgrade first, then the 11 from the rollback.
	waitForExit(t, agent, 2*time.Minute, selfupdate.ExitRolledBack)
	agent.SetBeforeRestart(nil)
	if v := agent.Version(); !strings.Contains(v, "0.0.2") {
		t.Fatalf("binary on disk after rollback reports: %s", v)
	}
	if !bakGone(agent) {
		t.Error("the .bak file should be gone once it has been restored")
	}

	restarted := time.Now().UnixMilli()
	hub.Start()
	waitFor(t, 2*time.Minute, "the rolled-back agent to reconnect as 0.0.2", func() bool {
		ds := hub.devices()
		return len(ds) == 1 && ds[0].AgentVersion == "0.0.2" && ds[0].LastSeen > restarted
	})
}
```

- [ ] **Step 2: 运行测试**

同 Task 20：对已完成功能的验证，第一次运行就应通过。

Run: `go test -tags e2e -count=1 -timeout 15m -run TestAgentUpgradeAndRollback -v ./internal/e2e/`
Expected: `--- PASS: TestAgentUpgradeAndRollback`，耗时约 2–3 分钟。

排障提示：
- `upgrade to 0.0.2: 404 agent_unavailable`：服务端没有导入可执行文件旁的 `agents/`。检查 Task 15 Step 6 的装配，以及服务端日志里的 `imported bundled agent binaries`。
- 采集端收到 `Upgrade` 但下载失败：看它拿到的 `url`。本测试设置了 `OVP_PUBLIC_URL`，所以是绝对地址 `http://127.0.0.1:<port>/dl/ovp-agent_0.0.2_<os>_<arch>`。
- 采集端回报 `managed install`：测试环境里漏进了 `OVP_INSTALL_TYPE`（`cleanEnv` 会清掉所有 `OVP_` 变量，确认没有被改动）。
- 等不到退出码 11：采集端的 60 秒确认超时没有生效，或回滚后没有以 11 退出——对照规格 7.8 第 6 步检查 `agent/upgrade`。

- [ ] **Step 3: 运行整个端到端套件**

Run: `go test -tags e2e -count=1 -timeout 20m -v ./internal/e2e/`
Expected: 四个测试全部 PASS：`TestEnrollReportAndReEnroll`、`TestBackfillAfterHubOutage`、`TestAdaptiveRateWhileWatching`、`TestAgentUpgradeAndRollback`；它们并行运行，总耗时约 4 分钟。

- [ ] **Step 4: 提交**

```bash
git add internal/e2e
git commit -m "test(e2e): cover agent upgrade, confirmation and rollback"
```

推送后确认 CI 的 `e2e` job（Task 18）为绿色。

---

## 规格澄清

写计划时遇到的规格歧义或空白，以及本计划采用的读法。没有改动规格文件；如果评审不同意某一条，改对应任务即可。

1. **`/dl/` 提供的文件形态**（规格 11、13）。规格说 `/dl/` 提供「采集端二进制与 `SHA256SUMS`」，而发布物是压缩包。规格 7.8 要求采集端把下载的文件直接试运行，所以 `/dl/` 提供的必须是**未压缩的可执行文件**。本计划定为 `ovp-agent_<version>_<os>_<arch>[.exe]`，`/dl/SHA256SUMS` 由服务端按仓库内容生成（与发布页那份针对压缩包的 `SHA256SUMS` 不是同一个文件）。服务端发布包和镜像里的 `agents/` 目录也按这个文件名存放。
2. **`Upgrade.url` 是绝对地址还是相对路径**（规格 6）。规格只说「服务端 `/dl/` 下的地址」。`public_url` 已配置时发绝对地址；未配置时服务端不知道自己的对外地址，发以 `/` 开头的路径，由采集端按 `OVP_HUB` 解析。已与采集端的实现确认一致：采集端把相对地址按 `OVP_HUB` 解析，并要求结果位于服务端主机的 `/dl/` 之下、文件不超过 64 MiB。因此 `public_url` 必须与采集端配置的 `OVP_HUB` 指向同一主机，否则推送的升级会被采集端拒绝。
3. **采集端的系统与架构矩阵**。规格 13 列了 `<arch>` 的取值和服务端的目标，但没有逐一列出采集端的目标。按总体设计 4.5：Linux 全部 7 种架构，Windows `amd64`、`arm64`，macOS `amd64`、`arm64`，共 11 个。
4. **`arm` 一律视为 `armv7`**。`Hello.arch` 是 `GOARCH`，对 32 位 ARM 只有 `arm`，分不出 v6/v7。项目只构建 ARMv7，所以服务端把 `arm` 映射到 `armv7`。
5. **更新检查的请求头**（规格 13：「只带 `User-Agent: OmniViewPlus`，不带版本号以外的任何标识」）。两句话略有出入（第二句似乎允许带版本号）。按更严格的读法：只发 `User-Agent: OmniViewPlus`，不带版本号，也不带 `Accept`、`X-GitHub-Api-Version`（GitHub 不要求）。Go 的 HTTP 客户端自动加的 `Accept-Encoding` 不属于标识信息。
6. **服务端自升级的确认条件**。规格 13 说「与 7.8 相同的替换与回滚流程」，但 7.8 的确认条件是「60 秒内收到 `Welcome`」，服务端没有这个概念。本计划定为：监听端口成功即确认（删除 `.bak`）；装配或监听失败则恢复 `.bak` 并以退出码 11 退出（`update.Settle`）。
7. **`update` 命令不负责重启服务**，只替换文件并提示用户重启。`ovp-hub update` 通过 `config.Load`（规格 19.2）读取与 `serve` 相同的配置；`--check` 之外的参数都交给它，所以镜像前缀的参数名是机械推导出的 `--update-github-mirror`。`ovp-agent update` 仍只读 `OVP_UPDATE_CHECK`、`OVP_GITHUB_MIRROR`、`OVP_INSTALL_TYPE` 和自己的 `--check`、`--github-mirror`，不读采集端配置文件：采集端配置加载函数的签名不在第 19 节里。
   另外，本计划假定 `config.Load` 对不认识的参数返回错误或把它放进剩余参数（两种情况 `ovp-hub update` 都以退出码 2 结束）。
8. **检查更新关闭时的行为**。`OVP_UPDATE_CHECK=false` 时：周期检查不运行；`POST /system/update-check` 返回 `409 update_disabled`；`update` 子命令拒绝执行；推送升级只能使用服务端自带的采集端文件，绝不联网。
9. **按需从 GitHub 取采集端只支持最新发布**。`ghrelease.Client` 只有 `Latest`，所以请求的版本既不在仓库里、也不是 GitHub 的最新版本时，返回 `404 agent_unavailable`。
10. **安装脚本的位置**。总体设计 3.1 把 `install.sh`、`install.ps1` 放在 `/scripts`，第 1 期规格第 3 节放在 `hub/installer`（作为模板内嵌）。按第 1 期规格。
11. **内置采集端目录的位置**。规格只说「发布包或 Docker 镜像内置的 `agents/` 目录」。定为**可执行文件所在目录下的 `agents/`**（解析符号链接之后），不新增配置项。相应地镜像里服务端装在 `/opt/ovp-hub/`。
12. **安装目录与自升级权限**（规格 7.7，已定）。服务端装在 `/opt/ovp-hub/`，目录属于服务用户，`ovp-hub.service` 把它列入 `ReadWritePaths`；采集端由 `ovp-agent install` 自己复制到 `/opt/ovp-agent/`（systemd、OpenRC）等位置。安装脚本只下载、校验并从临时目录调用 `ovp-agent install`。
    规格没有说明 `--no-service` 时二进制放在哪里、由谁放。本计划定为：`--no-service` 不调用 `ovp-agent install`，由脚本把文件放到 `/usr/local/bin/ovp-agent`（OpenWrt 为 `/usr/bin/ovp-agent`，Windows 为 `%ProgramFiles%\OmniViewPlus\agent\`）。`--uninstall` 先运行已安装文件的 `uninstall`，再清理可能残留的文件；`ovp-agent uninstall` 是否自行删除二进制不影响结果。
13. **升级结果没有推送给界面**。`UpgradeResult` 目前只写服务端日志。规格第 12 节的 SSE 事件表里没有升级事件，本计划不擅自新增；界面可以通过设备的 `agent_version` 变化判断升级是否完成。
14. **发布的时间窗**。release-please 先创建 Release，GoReleaser 几分钟后才传完附件；其间 `releases/latest` 指向一个还没有附件的版本。影响与处理见 Task 19 Step 7。
15. **SBOM**。总体设计 10.4 提到 SBOM，第 1 期规格没有要求。镜像构建里显式关闭（`sbom: false`），留到以后。
16. **端到端测试的范围**。规格第 17 节的端到端清单里还有「告警触发与恢复」，属于告警计划（计划 5），本计划不包含。验收标准 2 的「两台机器得到两台设备」无法在单机上验证（同一台机器指纹相同）；本计划验证了它的另一半：同一台机器重复登记不产生重复设备。

## 自查记录

**规格覆盖**（规格章节 → 任务）：

| 规格要求 | 任务 |
|---|---|
| 13：`Release`、`Client`、`Latest`、`Download`、`VerifySums`，内置公钥，镜像前缀只作用于下载 | 1、3、4 |
| 13：私钥只在机密 `OVP_RELEASE_SIGNING_KEY`；签名工具 | 1、2、19 |
| 13：启动 5 分钟后首次检查、之后每 24 小时；结果写 `settings` 三个键 | 8 |
| 13：采集端二进制仓库 `<data_dir>/agents/<version>/`，启动导入、按需下载校验；`/dl/` 只提供不低于服务端版本的文件 | 7、9、13、15 |
| 13：`ovp-hub update` / `ovp-agent update`，`--check`，受管安装只提示 | 14、15 |
| 13：`OVP_INSTALL_TYPE` 判定 | 6 |
| 13：发布物命名与架构矩阵 | 5、17 |
| 11：`POST /system/update-check`（admin）、`POST /devices/{id}/upgrade`（operator）；契约与角色测试 | 10 |
| 11：`GET /install.sh`、`/install.ps1`、`/dl/{file}`（白名单） | 13 |
| 15.1：`install.sh` 全部参数、SHA-256 校验、GitHub 回退与镜像、四种服务管理器 | 11 |
| 15.1：`install.ps1`；`deploy/install-hub.sh`、`docker-compose.yml` | 12、16 |
| 15.2：两个镜像的架构、用户、卷、端口、健康检查、`OVP_INSTALL_TYPE=docker`、内置全部采集端 | 16、17 |
| 15.3：`ci.yml` 的交叉编译、QEMU 冒烟、前端、OpenAPI 校验、语言包检查、快照构建 | 18 |
| 15.3：`release-please.yml`、`release.yml` | 19 |
| 4：`-ldflags -X` 注入 `meta.Version/Commit/Date` | 17 |
| 17：端到端——登记、上报、断线补传、自适应上报、采集端升级与回滚 | 20、21、22 |
| 17：版本比较与签名校验的单元测试（签名部分；版本比较在计划 1） | 1、4 |
| 总体设计 15.1：检查更新不带设备或用户信息；可完全关闭 | 3（`TestLatestSendsOnlyUserAgent`）、8（`TestDisabledNeverContactsGitHub`）、9、14 |
| 验收 4：mipsle 二进制不超过约 8MB | 18（`qemu-smoke`） |
| 验收 13：篡改过的发布文件被拒绝 | 4、7、9、11、12、14 的篡改用例 |

不在本计划：`site.yml`、官网、`LICENSE`/`README` 等（计划 8）；网页面板（计划 6）；告警（计划 5）。`.goreleaser.yaml` 用通配 `LICENSE*`、`NOTICE*` 引用计划 8 的文件，它们还不存在时构建照常进行。

**占位符检查**：全文没有「待定」「稍后实现」之类的步骤；每个代码步骤都给出了完整文件内容。配置字段与加载函数、数据库文件名、命令表与装配标记、`.bak` 命名、`hub/webui/dist` 的忽略规则已按规格 7.7、19.1、19.2 写死。错误 schema 名 `Error`、`setup`/`login`/`enroll-tokens` 的请求与响应体、装配字段 `a.api`、初始化闸门、空请求体的 CSRF 规则、`nowebui` 标签已按计划 4 与规格 19.3 写死。Task 10 的路由测试只用共享装配包 `hub/hubtest`（规格 19.3），没有自带装配；安装处理器的 HTTPS 判定调用 `api.IsHTTPS`（规格 19.3）并有表驱动测试（Task 13 的 `TestHubURLScheme`）。全文不再有需要实施者先核对其他计划才能落笔的假定。

**类型一致性**（跨任务核对过的名字）：
- `ghrelease`：`VerifySums`、`ParseSums`、`Sign`、`GenerateKey`、`PublicFromSeed`、`PubkeySource`、`SetPublicKeyForTesting`、`ErrNoKey`/`ErrBadSignature`/`ErrNotListed`/`ErrChecksum`/`ErrNoRelease`、`ArchName`、`BinaryName`、`ArchiveName`、`Extract`——Task 1/3/4/5 定义，Task 7/9/11/14/15/17/20 使用，签名一致。
- `ghtest`：`New(tb, repo)`、`Publish`、`Replace`、`SetAPIStatus`、`Requests`、`Client`、`TarGz`、`Zip`——Task 3 定义，Task 4/5/7/8/9/10/11/14 使用。
- `update`：`AgentFile`、`AgentFileName`、`ParseAgentFileName`、`OpenRepo`、`Repo.Import/Get/Lookup/Path/List/Newest/Sums/Fetch`（Task 7）；`Options`、`Service`、`New`、`Run`、`CheckNow`、`Status`、`ErrDisabled`、`Key*`、`Settings`/`Devices`/`Agents`（Task 8）；`OpError`、`UpgradeOutcome`、`Upgrade`（Task 9）；`RegisterRoutes`（Task 10）；`SelfUpdate`、`Settle`（Task 15）。Task 13 的 `installer` 使用 `Repo.Get/Path/Sums` 与 `ParseAgentFileName`；Task 17 的 `bundleagent` 与 Task 20 的 `BundleAgent` 使用 `AgentFileName`。
- `installer`：`Options{Repo, PublicURL, Version}`、`New`、`Handler.Register(mux)`（Task 13），Task 15 按此调用。
- `updatecmd`：`Options` 的 11 个字段、`Run`、`EnabledFromEnv`（Task 14），Task 15 的两个 `runUpdate` 按此填充。
- 脚本与服务端的约定：占位符 `@@HUB_URL@@`；`/dl/SHA256SUMS` 每行 `<hex><两个空格><文件名>` 且按版本升序（`Repo.Sums` 产出，`install.sh` 的 `pick_line` 与 `install.ps1` 的 `Select-SumLine` 取最后一个匹配行）。
- JSON 字段：`Status` 的 `enabled`/`checked_at`/`latest`/`available`/`notes_url` 与 `openapi.yaml` 的 `UpdateStatus`、规格 11 的 `about.update` 一致；`UpgradeOutcome` 的 `device_id`/`from_version`/`version` 与 `DeviceUpgradeResponse` 一致。
- 第 19 节的签名：`selfupdate.Replace/Pending/Confirm/Rollback/ExitRestart/ExitRolledBack`、`store.GetDevice/GetSetting/SetSetting/CreateDevice/UpdateDeviceHello/Write/ErrNotFound`、`ingest.Online/SendUpgrade/OnUpgradeResult/NewToken`、`api.Handle/WriteJSON/Error/DecodeJSON/Audit/New/Handler`、`auth.RoleAdmin/RoleOperator`、`clock.Clock/NewFake/Advance`、`semver.Compare/Valid` 均按原样使用，未改名、未改参数。
