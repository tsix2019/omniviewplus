# Contributing to OmniViewPlus

Thank you for helping. This document explains how the repository is organised and what a change needs before it can be merged.

By taking part you agree to follow the [Code of Conduct](CODE_OF_CONDUCT.md). Security problems are reported privately; see [SECURITY.md](SECURITY.md).

## Before you start

- **Bugs**: open an issue with the bug form. Include versions, platform and logs.
- **Features**: open an issue with the feature form before writing code, and check the [roadmap](docs/ROADMAP.md) first. Work is organised in phases and features are not pulled forward across phases.
- **Out of scope**: remote terminal, file management, remote command execution, an application launcher, deep packet inspection, running the hub on routers, and dependencies on external databases. Requests for these are closed with a pointer to the design document.
- **Questions**: write to <tsix2019@gmail.com>.

## Repository layout

| Path | Contents |
|---|---|
| `proto/` | Project metadata, the agent protocol (Protobuf), validation, metric names and `openapi.yaml` |
| `agent/` | The agent (`ovp-agent`) |
| `hub/` | The hub (`ovp-hub`) |
| `internal/` | Code shared by hub and agent, end-to-end tests and the agent simulator |
| `web/` | The web panel (Vue 3 + TypeScript) |
| `site/` | This project's website and documentation (VitePress) |
| `scripts/`, `deploy/` | Build scripts, Dockerfiles, Compose file, systemd unit, nginx example |
| `packaging/` | Platform packages and their tests: the NAS packages and templates (`synology/`, `qnap/`, `fnos/`, `unraid/`, `casaos/`, `truenas/`, tested by `nas/`), OpenWrt, Proxmox VE, Helm, iStore and the shared icons |
| `docs/` | Design documents, research, the roadmap and maintainer procedures (`docs/maintainers/`) |

`agent/` and `hub/` depend only on `proto/` and `internal/`, never on each other.

## Toolchain

| Tool | Version |
|---|---|
| Go | 1.26 |
| Node.js | 22 LTS |
| pnpm | 10 |

The repository is a single Go module, `github.com/tsix2019/omniviewplus`. Everything is built with `CGO_ENABLED=0`.

## Building and testing

### Go

```sh
sh scripts/test.sh                        # go vet and go test, with -tags nowebui
sh scripts/build.sh                       # builds ovp-hub and ovp-agent into bin/
OVP_BUILD_TAGS=nowebui sh scripts/build.sh
```

The `nowebui` build tag embeds a placeholder page instead of the web panel, so the Go code can be built and tested without building `web/` first. Without the tag the hub needs the built panel; `sh scripts/embed-web.sh` builds `web/` and copies it to where the hub embeds it.

CI runs the same tests with the race detector (`go test -race -tags nowebui ./...`), which needs cgo.

A few tests of the installers and the update helper need root and skip otherwise, so they never run on GitHub's runners: `agent/cmd/ovp-agent/helperguard_linux_test.go`, and the root cases in `hub/installer/installsh_unix_test.go`, `agent/upgradehelper/helper_test.go` and `deploy/install-hub_uninstall_test.go`. The last one, for `deploy/install-hub.sh`, also needs an `ovp-hub` user (for example `useradd --system --user-group --no-create-home --shell /usr/sbin/nologin ovp-hub`) and skips without one. If you change the install scripts, the systemd units or the update helper, run them as root, or in a container as root, as well.

The agent binary has a size limit (`-trimpath -ldflags "-s -w"`, `CGO_ENABLED=0`): 16 MiB (16,777,216 bytes) for each of the 12 release targets. CI builds all of them with `go run ./internal/agentsize -config .goreleaser.yaml -out build/agentsize` and fails when one is over the limit. The largest are linux/mips and linux/mipsle, at about 11.5 MB.

Migrations of a version that is not released yet may still change: `hub/store/migrations/0004_v04.sql` gets additions until v0.4 is released. A development database that an earlier commit already migrated to that version does not get them, so delete it and start again.

### The release signing key

Releases are signed with an Ed25519 key. Its public half has three copies: `internal/ghrelease/pubkey.go`, `deploy/install-hub.sh` and the Proxmox VE script `packaging/proxmox/omniviewplus-lxc.sh`. The private half exists only as the secret `OVP_RELEASE_SIGNING_KEY` of the GitHub Environment `release`, which only `v*` tags may use; every release job that needs it declares `environment: release`. The OpenWrt feed keys `OVP_OPENWRT_USIGN_KEY` and `OVP_OPENWRT_APK_KEY` live in the same Environment (see [docs/maintainers/openwrt-feed.md](docs/maintainers/openwrt-feed.md)). Until the real key is generated, all three copies hold an all-zero placeholder: every build is then a development build without signature protection (see `SECURITY.md`), and the release workflow stops at `relsign check`. To create the key, once:

```sh
go run ./internal/ghrelease/cmd/relsign keygen -write internal/ghrelease/pubkey.go   # prints the private key once
go run ./internal/ghrelease/cmd/relsign pem   # in deploy/install-hub.sh and packaging/proxmox/omniviewplus-lxc.sh, make this the value of RELEASE_KEY_PEM (between the BEGIN/END OVP RELEASE KEY lines)
```

Store the printed private key as the `OVP_RELEASE_SIGNING_KEY` secret of the `release` Environment (`gh secret set OVP_RELEASE_SIGNING_KEY --env release --repo tsix2019/omniviewplus`) and nowhere else; do not keep a repository-level secret of the same name. `deploy/install-hub_sig_test.go` fails until the key in `install-hub.sh` matches `pubkey.go`, and `TestReleaseKeyMatchesPubkeyGo` in `packaging/proxmox/` does the same for the Proxmox VE script. The real key was generated on 2026-12-18. To build a development binary with the all-zero placeholder instead (the end-to-end tests do this, so a pushed upgrade is checked by SHA-256 only), add the build tag `ovp_devkey`; release builds never use it.

### NAS packages

The NAS packages only place the release's agent binary or image, turn the platform's settings into `OVP_*` variables and register the service. `go test ./packaging/nas/` checks every NAS file: the Compose files against the agent container model of `deploy/docker-compose.yml`, the unRAID templates, the TrueNAS catalog templates, and the package scripts, which it runs on Linux only (they need GNU tar and skip on Windows and macOS). Vendor tools (QNAP's QDK, fnpack, the TrueNAS catalog's `ci.py`) run only in `.github/workflows/nas.yml`. How the packages are built and attached to a release, and the maintainer steps they still need, are in [docs/maintainers/nas-packages.md](docs/maintainers/nas-packages.md). A NAS page on the site stays "Not verified" until someone has followed it on a real device and recorded the model and version.

### Mobile app

`.github/workflows/mobile.yml` checks `mobile/` on pull requests (types, lint, Jest, the generated files, the Android manifests and iOS entitlements, Android debug builds). The release builds the app only once `mobile/release-cert.sha256` pins the certificate of the Android release keystore; the keystore is a secret of the GitHub Environment `release`, and the job that signs with it runs only `zipalign` and `apksigner`. How to set that up, and why the published IPA has no push, is in [docs/maintainers/mobile.md](docs/maintainers/mobile.md); the secrets are listed in [docs/maintainers/release-secrets.md](docs/maintainers/release-secrets.md).

### Web panel

```sh
pnpm --dir web install
pnpm --dir web run typecheck
pnpm --dir web run test
pnpm --dir web run build
```

`pnpm --dir web run dev` starts the Vite dev server. The build output `web/dist` is not committed.

### Website

```sh
pnpm --dir site install
pnpm --dir site run test     # unit tests of the site scripts
pnpm --dir site run check    # metadata consistency check
pnpm --dir site run dev      # local preview
pnpm --dir site run build    # production build, fails on dead internal links
```

## Rules for changes

### Commits and pull requests

- Use [Conventional Commits](https://www.conventionalcommits.org/): `feat:`, `fix:`, `docs:`, `refactor:`, `test:`, `chore:` and so on. The changelog and version numbers are generated from commit messages by release-please, so do not edit `CHANGELOG.md` by hand. Nothing has been released yet; the first public release is v0.4.0, which the maintainer sets with a `Release-As: 0.4.0` footer on a commit to `main`.
- Release builds are reproducible: a re-run of a release workflow must produce byte-identical agents, because hubs check bundled agents against the signed `SHA256SUMS` (so `meta.Date` is the commit date, never the build date).
- Keep a pull request to one topic. Fill in the pull request template.
- Commit messages, code identifiers, comments and log messages are written in English.

### Code

- New Go dependencies need a justification in the pull request. The project keeps a short allowlist and prefers the standard library.
- The web panel does not use a UI component library.
- `proto/openapi.yaml` is the single source of the REST API. Change it in the same pull request as the handler.
- The generated `proto/ovp/v1/agent.pb.go` is committed. Regenerate it with `sh scripts/gen.sh` when `agent.proto` changes.
- Project name, repository address, site address and contact email are defined once in `proto/meta/meta.go`. Do not hard-code them elsewhere in Go code.
- Never add a feature that lets the hub run commands on, open a shell on, or read or write arbitrary files on a monitored machine.

### Tests

- New behaviour comes with tests. Every REST route has a contract test against `openapi.yaml` and a test for its role restriction.
- Code that depends on time takes a clock through an interface (`internal/clock`). Tests do not wait with fixed sleeps.

### Languages

- The web panel, the mobile app and the website are available in English, Simplified Chinese, Traditional Chinese and Japanese. English and Simplified Chinese are complete in every pull request; see [Translations](#translations) for the other two.
- Every user-visible string goes into both `en.json` and `zh-CN.json` of the web panel (`web/src/i18n/`) and of the mobile app (`mobile/src/i18n/`); parity tests in both check that the keys match, and `scripts/i18n-check.mjs` runs the same rules plus the optional locales in CI.
- The documentation is bilingual. A change to a page under `site/` must update the English page and its counterpart under `site/zh/` in the same pull request.
- A platform or feature that has not been verified in a real environment is marked as unverified in the documentation (see "Tested platforms" in the README and the install-script page).

## Translations

User interfaces are translated with plain JSON files; logs and command-line output of `ovp-hub` and `ovp-agent` stay in English.

| Part | Files | Placeholders |
|---|---|---|
| Web panel | `web/src/i18n/<locale>.json` | `{name}` |
| Mobile app | `mobile/src/i18n/<locale>.json` | `{{name}}` |
| Website | `site/<locale>/…` pages and `site/.vitepress/locales/` | — |

Locales: `en` (the source), `zh-CN`, `zh-TW`, `ja`.

**Rules checked by CI** (`node scripts/i18n-check.mjs <dir> --placeholders vue|i18next`):

- `en` and `zh-CN` must contain exactly the same keys. A pull request that adds a string adds it to both.
- `zh-TW` and `ja` may lack keys; the app shows English for them and CI prints a warning. Keys that do not exist in `en.json`, empty strings and placeholders that differ from English fail.

**Traditional Chinese** is generated from Simplified Chinese with [OpenCC](https://github.com/nk2028/opencc-js) (Taiwan standard with phrase conversion). Do not edit `zh-TW.json` directly. Fix a wrong word or phrase in the phrase lists at the top of `site/scripts/zh-tw.mjs`; they apply to the app strings and the website pages alike. Only a string that no phrase can fix goes into `zh-TW.overrides.json` next to `zh-TW.json`, with the same nesting and each value written as `{"$src": "<the zh-CN text>", "$tw": "<the Traditional text>"}`; generation fails when the zh-CN text changes or the key is removed, so the override gets reviewed again. Then run `pnpm --dir site run zh-tw:json`. CI runs `pnpm --dir site run zh-tw:check`, which fails when the committed `zh-TW.json` differs from the generated output, so commit the regenerated file together with any change to `zh-CN.json` or the overrides. Website pages under `site/zh-TW/` are generated from `site/zh/` at build time.

**Japanese** was drafted by machine translation and is labelled as a draft. Corrections by native speakers are very welcome: edit `ja.json` or the pages under `site/ja/`. Pages that do not exist in `site/ja/` link to the English page.

On the website, the core pages listed in `JA_REQUIRED` (`site/scripts/ja-pages.mjs`) must exist in Japanese; `pnpm --dir site run check` fails without them and only warns about the other missing ones. A Japanese page translates the English page at the same path and follows these rules, which `check` and `build` enforce:

- The first line after the title is the notice `::: info 機械翻訳` with a link to this section (the home page has it as `ovp.hero.notice`).
- Code blocks, commands, configuration keys, URLs and anchors stay as in English. Every heading ends with the English heading's anchor, for example `## 必要なもの {#what-you-need}`, so that links to `#what-you-need` work in both languages.
- Links point to `/ja/…` where a Japanese page exists, otherwise to the English page.

For an English page without a Japanese page, the build creates a stub at `/ja/<page>` (`site/ja/[page].md`) that links to the English page, so that the language menu never leads to a missing page. Translating a page means creating `site/ja/<page>.md`; the stub then disappears by itself.

**A new language**: open an issue first. It needs a locale file per part, an entry in the locale lists (`web/src/i18n/index.ts`, `mobile/src/i18n/index.ts`, `site/.vitepress/config.ts` with a file in `site/.vitepress/locales/`, `LOCALE_DIRS` in `site/scripts/platform-pages.mjs` and `BUILD_LOCALES` in `site/scripts/ja-pages.mjs`, `scripts/i18n-check.mjs`) and the hub's accepted values for the account language.

Both generated and machine-drafted translations need review by native speakers; until a language has been reviewed, the release notes say so.

## License

By contributing you agree that your contribution is licensed under the [Apache License 2.0](LICENSE).
