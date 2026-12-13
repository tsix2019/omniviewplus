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

Both follow decisions P3-g and P3-y (not privileged, not root).
`packaging/nas/unraid_test.go` turns each template into the `docker run`
options Unraid builds from it and runs the same checks as for every Compose
file; `unraidAllowed` lists the only differences, with the reasons:

- **Hub:** `--user 99:100` (nobody:users) and the appdata folder
  `/mnt/user/appdata/omniviewplus-hub` on `/data`. Unraid's Docker manager
  creates a missing appdata folder with owner 99:100; a folder that already
  exists must be given to 99:100 first. UID 99 is also the SMB guest user, so
  keep the appdata share private (not exported or public): `master.key` and
  `ovp.db` are mode 0600 but owned by 99.
- **Agent:** the image's own user 10001, never 99:100 (decision P3-y). With
  the host PID namespace, a UID shared with SMB guests and most community
  containers could read their environment and signal their processes. Its
  state is the Docker volume `omniviewplus-agent-state` (the State path's host
  value is a volume name, which the Docker manager passes to `docker run`
  unchanged; Docker gives a new volume to user 10001). Deleting the Docker
  vDisk or directory deletes the volume, and the agent then needs a token
  again.
- **Agent root mount:** the host's `/` is mounted `ro`, not `ro,rslave`.
  Unraid's Docker manager accepts only `rw`, `ro` and their `,slave` /
  `,shared` variants and silently turns any other value into `rw`. `ro,slave`
  on `/` needs `/` to be a shared or slave mount in Docker's mount namespace,
  which is not verified on Unraid. Unraid makes `/mnt` rshared, so `/mnt` is
  mounted a second time on `/host/root/mnt` with `ro,slave`: disks and shares
  mounted under `/mnt` after the agent started show up too (not verified).
- **Disks mounted later are probably writable in the container.** Read-only
  applies to the file systems mounted when the agent starts. A mount that
  arrives later through slave propagation keeps the options of the host
  mount, so a disk mounted under `/mnt` while the agent runs is probably
  writable inside the container wherever its file permissions allow user
  10001 (Unassigned Devices often mounts NTFS and exFAT disks for everyone).
  The agent only reads; the risk is a compromised agent. We keep the `/mnt`
  slave mount (decision P3-y) because the alternative, no propagation, hides
  such disks until the agent restarts, and the reference Docker model
  (`rslave` on `/`) has the same property on other hosts. Restarting the
  agent after mounting a disk makes it read-only there too (probably; Docker
  makes read-only binds recursive on recent kernels). `<Requires>` and the
  Host /mnt description say so.
- **Mounts are pinned while the agent runs.** The agent's mount namespace
  holds a copy of every file system that was mounted when it started.
  Unmounting or detaching an Unassigned Devices disk or a remote share,
  closing an encrypted disk (`cryptsetup close`) or exporting a pool can fail
  with "busy", or the kernel keeps the disk in use after Unraid shows it as
  unmounted, which makes unplugging it unsafe. Stop the agent container first
  and start it again afterwards. The array is not affected, because Docker
  stops before the array. `<Requires>` and the Host root description say so.
- The Docker socket is not part of the template. `<Requires>` explains how to
  add it (`--group-add` with the socket's group, usually 0 on Unraid) and
  warns that it makes the container root-equivalent on the host.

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
   token, Apply. Check that the generated `docker run` command (shown on
   Apply) has `-v 'omniviewplus-agent-state':'/var/lib/ovp-agent':'rw'` and
   no `--user`, that `docker volume ls` lists `omniviewplus-agent-state`, and
   that `ps -o user,pid,cmd -C ovp-agent` on the host shows user 10001. The
   server appears in the panel within a minute, and its disk usage includes
   the array and the pools. Note whether the Docker manager left a stray
   directory named `omniviewplus-agent-state` (it tries to create missing
   host paths).
5. With the agent running, mount a disk with Unassigned Devices: check that
   it shows up without restarting the agent (the `/mnt` slave mount). Then
   test whether it is writable inside the container:
   `docker exec omniviewplus-agent touch /host/root/mnt/disks/<disk>/ovp-write-test`
   (and remove the file on the host if it was created). Repeat for a disk
   mounted before the agent started and for the same disk after restarting
   the agent; both should fail with "Read-only file system". Record the
   results, and if the later mount is writable, note it on the Docker page
   too (the reference model's `rslave` behaves the same).
6. With the agent running, unmount that disk again, and unmount a disk that
   was mounted before the agent started. Record whether Unassigned Devices
   reports "busy" or claims success while `grep <device> /proc/*/mountinfo`
   still finds it in the agent's namespace. Then stop the agent, unmount, and
   confirm that the documented workaround works.
7. Remove both containers and add them again (same appdata folder, same
   volume). The hub keeps its data and the agent stays the same device.
8. Optional: add the Docker socket as described in `<Requires>` and check that
   the containers appear. Record the socket's group ID.

## Submit

1. Open <https://ca.unraid.net/submit>, start a submission, enter
   `https://github.com/tsix2019/omniviewplus-packages`.
2. Run Validate and Scan. The agent template uses the host network and PID
   namespace and read-only host mounts; `<Requires>` explains why. If the
   moderators ask for changes, make them in `packaging/unraid/` first and copy
   them over.
3. After approval, search CA for "OmniViewPlus" and install from there once.
