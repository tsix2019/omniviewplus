# OmniViewPlus app store source for CasaOS and ZimaOS

This directory is the source of a third-party app store in IceWhaleTech's v2
store protocol (<https://github.com/IceWhaleTech/CasaOS-AppStore>, `docs/specs/`,
checked 2026-12-13): `store-config.json`, `supported-languages.json` and one
directory per app under `Apps/`, each with a `docker-compose.yml` that carries
a top-level `x-casaos` block, an icon and screenshots.

| App | `x-casaos.id` | Compose project | Service (`main`) |
|---|---|---|---|
| `Apps/OmniViewPlusHub` | `io.github.tsix2019.omniviewplus.hub` | `omniviewplus-hub` | `hub` |
| `Apps/OmniViewPlusAgent` | `io.github.tsix2019.omniviewplus.agent` | `omniviewplus-agent` | `agent` |

Both containers follow decision P3-g: user 10001, not privileged, named
volumes for data. The agent has the read-only host mounts of
`deploy/docker-compose.yml` and `HOST_ROOT`; the Docker socket is an opt-in
(commented out in the file, described in the install tip, with the warning
that it makes the container root-equivalent on the host).
`packaging/nas/casaos_test.go` checks the store files, and every Compose file
also goes through the shared checks of `packaging/nas`.

## Release

Clients do not read these files directly. On every release (not for
pre-releases), the release workflow

1. copies the store files only (`Apps/`, `store-config.json` and
   `supported-languages.json`, not `storecheck/`, this README or
   `set-version.sh`) and pins both apps to the release with
   `sh set-version.sh X.Y.Z <copy>` (image tag and `x-casaos.version`),
2. builds the static store with `IceWhaleTech/build-appstore-action`
   (tag `v1.1.3`, commit `c9bb47fad5b32d7928a07978fad68801f52e910f`) and the
   base URL `https://tsix2019.github.io/omniviewplus/casaos`,
3. publishes the result, so that ZimaOS users add the store with:

```
https://tsix2019.github.io/omniviewplus/casaos/store.json
```

The build checks that the images exist and support the declared
architectures (`amd64`, `arm64`), so it runs only after the images of a
release are published.

## CasaOS (not ZimaOS)

The v2 documentation only mentions ZimaOS. CasaOS 0.4.x adds third-party
stores from a zip URL (the v1 format). Whether CasaOS can use this store is
**not verified**. Until it is, CasaOS users install with Custom Install >
Import: paste the content of an app's `docker-compose.yml` and replace
`latest` with a release such as `0.5.0`.

## Not verified on a device

- importing `store.json` in ZimaOS and installing both apps;
- named volumes in the CasaOS/ZimaOS app UI (the official apps mostly use
  bind mounts under `/DATA/AppData`; the store rules found no requirement);
- `rslave` on the root mount (needs `/` to be a shared mount on the host);
- the group of `/var/run/docker.sock` for the socket opt-in.

## Screenshot

`screenshot-1.png` is a generated placeholder (`packaging/icons`). Replace it
with a real screenshot of the panel once one exists.

## Official store

The apps are not submitted to the official IceWhaleTech store. Doing so would
be a pull request to `IceWhaleTech/CasaOS-AppStore` that adds copies of the two
app directories (see its `CONTRIBUTING.md`); this is a manual step for the
maintainer.
