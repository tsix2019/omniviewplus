# Helm chart

The chart lives in `packaging/helm/omniviewplus`. Every full release publishes
it as an OCI artifact:

```
oci://ghcr.io/tsix2019/charts/omniviewplus
```

## How a release publishes it

The `chart` job of `.github/workflows/release.yml` runs after the `publish`
job, so the release has passed every check and both images exist with their
version tag (the `images` job moves `latest` separately, and only for the
release that is Latest by version). It packages the chart with the version of
the tag (without the leading `v`) as both the chart version and the app
version, so chart `0.5.0` installs the images tagged `0.5.0`:

```sh
helm package packaging/helm/omniviewplus --version 0.5.0 --app-version 0.5.0
```

The versions in `Chart.yaml` (`0.0.0` and `latest`) are placeholders and are
never published.

- **Pre-releases are not published.** A tag with a `-` or `+` part
  (`v1.0.0-rc.1`, `v1.0.0+x`) gets no chart, the same rule as the package
  managers and the NAS packages: the `release` job classifies the tag once
  (`scripts/release-version.sh`), and these jobs run only for class `full`.
- **No extra secret.** The job signs in to ghcr.io with the workflow's own
  `GITHUB_TOKEN`, which has `packages: write` in this job (as in the jobs that
  push the images). Its push step passes the token to helm on standard input,
  never as an argument. The token is the job's token, though, not the step's:
  the action runner makes it available to every step of the job, so setup-helm
  is given `token: ""` (it does not need one) and the Helm binary that receives
  the token is checked first against a SHA-256 pinned in the workflow
  (`HELM_SHA256`, the `linux-amd64/helm` of v4.3.3, identical to the binary in
  the `alpine/helm:4.3.3` image), not only against get.helm.sh's own checksum.
  The job runs in the `release` environment, which admits only `v*` tags (see
  docs/maintainers/package-managers.md, One-time setup).
- **Never a rollback, never a replacement.** Before pushing, the job checks the
  registry. If this version is already there (a re-run), it is left as it is
  and only its appVersion is checked. If a newer version is there (a backport
  tag such as v0.4.9 after v0.5.0), nothing is pushed and the job prints a
  notice. The newest version is the one helm resolves without `--version`; if
  that lookup fails (no chart yet, or the registry did not answer), the push
  goes ahead. That gap is harmless: an older chart version never changes what
  `helm install` picks by default, which is the newest. **Re-running the job is
  always safe.**
- The job packages, pushes and checks in one job, so there is no artifact in
  between that another job could replace.
- After pushing, it signs out and tries to read the chart anonymously. If that
  fails it prints a warning (see below); the release is not affected.

## After the first release (once)

GitHub creates the package on the first push and may make it private. The job
then prints a warning that the chart cannot be pulled anonymously. To fix it:

1. Open the profile page of `tsix2019` on GitHub, tab Packages, package
   `charts/omniviewplus`.
2. Package settings, Change visibility, Public.
3. On the same page, under "Manage Actions access", check that the repository
   `tsix2019/omniviewplus` has the role Write. A package pushed by this
   repository's workflow is normally linked to it. If a package of that name
   already existed before the first release and is not linked, the push fails
   with a permission error until the repository is given Write here.

Then check from a machine that is not signed in to ghcr.io:

```sh
helm show chart oci://ghcr.io/tsix2019/charts/omniviewplus --version <version>
```

## Changing the chart

- `bash packaging/helm/test.sh` lints the chart, renders it with several sets of
  values, validates every render with kubeconform and asserts on what the
  specification fixes (one replica, probes on `/healthz`, non-root, read-only
  host mounts). The Go tests in `packaging/helm` check the renders
  structurally. CI runs both on every pull request (job `packaging` of
  `ci.yml`, with `OVP_TEST_HELM=1`, so a missing helm fails instead of
  skipping), and packages the chart the way the release does.
- The tools are pinned: Helm 4.3.3 in `ci.yml` and `release.yml` (installed
  by `azure/setup-helm`, pinned by commit, with checksum verification
  required, then checked against `HELM_SHA256`), and kubeconform 0.8.0 in
  `ci.yml` only (the release does not run it). To update Helm,
  change `version` and `HELM_SHA256` in both workflows together; take the
  digest of `linux-amd64/helm` from the release tarball and compare it with
  the binary in the matching `alpine/helm` image.
- A change to `values.yaml` is a change to the public interface of the chart.
  Document it in `site/guide/install-kubernetes.md` and
  `site/zh/guide/install-kubernetes.md` in the same pull request.
- The hub is a single replica because it stores its data in SQLite. Do not make
  the replica count configurable.

## Withdrawing a chart version

A published version can be deleted on the package page (Package settings,
Manage versions). Prefer publishing a fixed patch release: people who already
pulled the broken version keep it either way.
