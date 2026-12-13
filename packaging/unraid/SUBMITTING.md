# Submitting the Unraid templates to Community Applications

The two templates in this directory work without Community Applications (CA):
an Unraid server can use them as user templates (see "Test on a real Unraid
server"). Listing them in CA is a manual step for the maintainer. Nothing here
is pushed or submitted automatically.

Verification status: **not verified** on a real Unraid server.

## What CA requires (checked 2026-12-13, public pages only)

Sources: <https://ca.unraid.net/submit>, <https://ca.unraid.net/submit/help>,
<https://ca.unraid.net/submit/help/repository-info-xml>,
<https://ca.unraid.net/submit/help/xml-field-reference>, the official starter
repository <https://github.com/unraid/unraid-community-apps-starter> and the
CA application policies (<https://forums.unraid.net/topic/87144-ca-application-policies/>).

- A public, active (not archived) GitHub repository with an OSI-approved
  `LICENSE` file in its root.
- One XML file per Docker app, kept under `templates/` (starter repository
  convention).
- `ca_profile.xml` in the repository root, with a non-empty `<Profile>`.
  `<Icon>`, `<WebPage>` and `<Forum>` are recommended.
- The submission is made in the web form: Start Submission, **Validate**,
  **Scan**, fix what they report, then submit for review. Approved apps appear
  after the next catalog build.
- The policies require two-factor authentication on the GitHub account and
  forbid extra commands after `docker run`. CA may rewrite or reject unsafe
  `<ExtraParams>` values.

## Why a separate repository

`ca_profile.xml` must be in the root of the submitted repository, but the
templates live in `packaging/unraid/` of the main repository (phase 3 spec,
section 4.4). The submission uses the shared side repository
`tsix2019/omniviewplus-packages` (a maintainer prerequisite of phase 3; it also
holds the Homebrew and Scoop manifests).

1. Make sure `tsix2019/omniviewplus-packages` exists, is public and has an
   Apache-2.0 `LICENSE` in its root.
2. Copy into it, from this directory:
   - `ca_profile.xml` to the repository root,
   - `omniviewplus-hub.xml` and `omniviewplus-agent.xml` to `templates/`.
3. Do not change `<TemplateURL>` in the copies. CA uses it as the template's
   identity. Unraid's Docker manager does not refresh installed templates from
   it (the refresh code in `DockerClient.php` is disabled), and the CA feed is
   built from the side repository, so **copy the templates again whenever they
   change here**.

## How the templates differ from the Compose files

Both follow decision P3-g (not privileged, not root). `packaging/nas/unraid_test.go`
turns each template into the `docker run` options Unraid builds from it and
runs the same checks as for every Compose file; `unraidAllowed` lists the only
differences, with the reasons:

- `--user 99:100` (nobody:users) for both containers, because Unraid's Docker
  manager creates a missing appdata folder with that owner.
- appdata folders instead of named volumes for `/data` and `/var/lib/ovp-agent`.
- The host's `/` is mounted `ro`, not `ro,rslave`. Unraid's Docker manager
  accepts only `rw`, `ro` and their `,slave` / `,shared` variants and silently
  turns any other value into `rw`. `ro,slave` needs `/` to be a shared or slave
  mount in Docker's mount namespace, which is not verified on Unraid. Docker
  starts after the array, so array and pool disks are visible; disks mounted
  later appear after a restart of the agent container.
- The Docker socket is not part of the template. `<Requires>` explains how to
  add it and warns that it makes the container root-equivalent on the host.

## Before submitting

1. A release exists, and both images on ghcr.io are public
   (`docker pull ghcr.io/tsix2019/omniviewplus-hub:0.5.0` works without
   signing in).
2. `go test ./packaging/nas/ -run Unraid` passes, and
   `xmllint --noout packaging/unraid/*.xml` prints nothing.
3. Both templates were tested on a real Unraid server (next section), and the
   "Verification status" of the Unraid pages of the site says so, with the
   Unraid version.

## Test on a real Unraid server

1. Copy both templates to `/boot/config/plugins/dockerMan/templates-user/`
   on the server, renamed to `my-omniviewplus-hub.xml` and
   `my-omniviewplus-agent.xml`.
2. Docker > Add Container > Template: pick `omniviewplus-hub`, Apply. Check
   that `/mnt/user/appdata/omniviewplus-hub` belongs to nobody:users, that
   `ovp.db` and `master.key` appear in it and that the log shows no permission
   errors. Open the web UI and create the administrator.
3. In the panel, Settings > Devices > Add device gives a device token;
   New enrollment token gives an enrollment token for several machines.
4. Add Container > `omniviewplus-agent`: fill in the hub address and one
   token, Apply. The server appears in the panel within a minute, and its disk
   usage includes the array and the pools.
5. Mount a disk with Unassigned Devices, restart the agent container and check
   that the disk shows up.
6. Remove both containers and add them again with the same appdata folders.
   The hub keeps its data and the agent stays the same device.
7. Optional: add the Docker socket as described in `<Requires>` and check that
   the containers appear. Record the socket's group ID.

## Submit

1. Open <https://ca.unraid.net/submit>, start a submission, enter
   `https://github.com/tsix2019/omniviewplus-packages`.
2. Run Validate and Scan. The agent template uses the host network and PID
   namespace and read-only host mounts; `<Requires>` explains why. If the
   moderators ask for changes, make them in `packaging/unraid/` first and copy
   them over.
3. After approval, search CA for "OmniViewPlus" and install from there once.
