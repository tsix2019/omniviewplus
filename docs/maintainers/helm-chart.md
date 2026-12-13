# Helm chart

The chart lives in `packaging/helm/omniviewplus`. Every full release publishes
it as an OCI artifact:

```
oci://ghcr.io/tsix2019/charts/omniviewplus
```

## How a release publishes it

The `chart` job of `.github/workflows/release.yml` runs after the `publish`
job, so the release has passed every check and both images exist with their
version tag (and `latest` has moved). It packages the chart with the version of
the tag (without the leading `v`) as both the chart version and the app
version, so chart `0.5.0` installs the images tagged `0.5.0`:

```sh
helm package packaging/helm/omniviewplus --version 0.5.0 --app-version 0.5.0
```

The versions in `Chart.yaml` (`0.0.0` and `latest`) are placeholders and are
never published.

- **Pre-releases are not published.** A tag with a `-` or `+` part
  (`v1.0.0-rc.1`, `v1.0.0+x`) gets no chart, the same rule as the package
  managers and the NAS packages.
- **No extra secret.** The job signs in to ghcr.io with the workflow's own
  `GITHUB_TOKEN`. Only this job and the ones that push the images get
  `packages: write`; only the push step gets the token, and helm reads it from
  standard input.
- **Re-running the job** pushes the same version again, which replaces it.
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
- The tools are pinned in `ci.yml` and `release.yml`: Helm 4.3.3 (installed by
  `azure/setup-helm`, pinned by commit, with checksum verification required)
  and kubeconform 0.8.0. Update both workflows together.
- A change to `values.yaml` is a change to the public interface of the chart.
  Document it in `site/guide/install-kubernetes.md` and
  `site/zh/guide/install-kubernetes.md` in the same pull request.
- The hub is a single replica because it stores its data in SQLite. Do not make
  the replica count configurable.

## Withdrawing a chart version

A published version can be deleted on the package page (Package settings,
Manage versions). Prefer publishing a fixed patch release: people who already
pulled the broken version keep it either way.
