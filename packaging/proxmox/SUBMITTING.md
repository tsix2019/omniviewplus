# Proxmox VE scripts and the community-scripts submission

This directory holds two versions of the Proxmox VE script (decision P3-m):

| | `omniviewplus-lxc.sh` (this repository) | `community/` (for community-scripts) |
|---|---|---|
| Who runs it | Users, from a release tag of this repository | Users of <https://community-scripts.org>, after the files are merged there |
| Container creation | `pct create` directly, no other script | The community-scripts engine (`build.func` from `community-scripts/core`) |
| Hub download | HTTPS; `SHA256SUMS.sig` must verify with the release key embedded in the script, then the archive's SHA-256 (D42, D43). No key, no OpenSSL 3 or a bad signature stops the install before a container exists | `fetch_and_deploy_gh_release`: HTTPS only, no signature check |
| Scripts taken from a branch | None. The usage line names a release tag; nothing downloaded is run | The engine and the install script come from `main` of the community repositories, as all their scripts do |
| Layout in the container | That of `deploy/install-hub.sh`: `/opt/ovp-hub` (owned by the `ovp-hub` user), data `/var/lib/ovp-hub`, settings `/etc/ovp-hub/ovp-hub.env`, the hardened `ovp-hub.service` from the release archive | Their convention: everything in `/opt/ovp-hub`, settings `/opt/ovp-hub/.env`, data `/opt/ovp-hub/data`, a short unit that runs as root (their rules forbid `useradd`) |
| Upgrades | Like a script install: the hub's signed self-update (`OVP_INSTALL_TYPE` is not set), or `deploy/install-hub.sh` run inside the container | `update` inside the container (`OVP_INSTALL_TYPE=package`: the hub and the panel only report new versions; the marker `/opt/ovp-hub/.install-type`, written again by `update`, makes `ovp-hub update` run by hand refuse too) |
| Setup code | `pct exec <id> -- cat /var/lib/ovp-hub/setup-code` | `cat /opt/ovp-hub/data/setup-code` inside the container |

Run this repository's script on a Proxmox VE node as root. Use the copy of a
release tag (replace `v0.5.0` with the release you install), read it, then run it:

```sh
curl -fsSLO https://raw.githubusercontent.com/tsix2019/omniviewplus/v0.5.0/packaging/proxmox/omniviewplus-lxc.sh
bash omniviewplus-lxc.sh --help
```

`packaging/proxmox/test.sh` (shellcheck, jq) and `packaging/proxmox/proxmox_test.go`
(Linux with OpenSSL 3, curl and bash) check both versions without a Proxmox VE host.

Getting listed on <https://community-scripts.org> is a separate, manual step that
only a maintainer can take. The rest of this page is the checklist for it.

## Before you start

community-scripts only accepts an application that meets all of these
(the "Application Requirements" block of their pull request template):

- [ ] The application is at least 6 months old (count from the first public release).
- [ ] The application is actively maintained.
- [ ] The repository has 1,000 or more GitHub stars.
- [ ] Official release archives are published.

Do not open a pull request before all four are true. It will be closed without review.

Their rules and templates change often, and the files in `community/` were
written without access to the current versions (pre-flight D1 was not
re-checked when they were added). Before anything else:

- [ ] Read the current rules:
      <https://github.com/community-scripts/DevScripts/blob/main/AGENTS.md> and
      <https://community-scripts.org/docs/contribution/readme>.
- [ ] Compare the fixed lines of `community/ct/omniviewplus.sh` and
      `community/install/omniviewplus-install.sh` with a current single-binary
      script of theirs (for example `ct/bark-server.sh` and
      `install/bark-server-install.sh` in DevScripts): the boot block in lines 2–4,
      the four header lines, `header_info "$APP"` to `catch_errors`, the skeleton
      of `update_script`, the seven lines from `start`, and in the install script
      the seven lines from `source /dev/stdin` and the last three lines.
      Take their current wording for those lines and update the assertions in
      `test.sh` to match. Keep the application lines.
- [ ] Check that `arch_resolve` in their `core.func` still defaults to
      `amd64` and `arm64`, and that category `9` is still "Monitoring & Analytics".

## Test on a real Proxmox VE host

Run these from the shell of a Proxmox VE node. Record the Proxmox VE version.

- [ ] Fresh install with default settings from your DevScripts fork (see below).
      The script ends with "Completed Successfully!" and prints `http://<IP>:4399`.
- [ ] `http://<IP>:4399` shows the setup page. Inside the container,
      `cat /opt/ovp-hub/data/setup-code` prints the setup code. Create the administrator.
- [ ] Inside the container (`pct enter <id>`): `systemctl --failed` lists nothing,
      and `/opt/ovp-hub/ovp-hub version` prints the released version.
- [ ] Inside the container, with the service's environment loaded:
      `(set -a; . /opt/ovp-hub/.env; set +a; /opt/ovp-hub/ovp-hub update --check)`
      reports the install as managed by a package manager and does not replace
      anything. (A plain shell does not load `.env`; the service does.)
- [ ] In the web panel, the update notice for the hub offers no "upgrade now"
      action, only the notice. (Its text says to use the system's package
      manager; for this container that means the `update` command.)
- [ ] Update: inside the container run `echo 0.0.0 >~/.ovp-hub`, then `update`.
      The service restarts on the latest release, the administrator account still
      exists, and `/opt/ovp-hub/.env` is unchanged.
- [ ] Install the agent on the Proxmox host with the command from the panel's
      "Add device" dialog. The host appears in the overview within 30 seconds.
- [ ] Repeat the fresh install on an arm64 host if you have one. If you do not,
      tick "arm64 not tested" in the pull request.

Also run this repository's `omniviewplus-lxc.sh` once on the same node (a
fresh install with the defaults, then `pct exec <id> -- systemctl --failed`).
After a successful run, update the "Verification status" section of
`site/guide/install-proxmox.md` and `site/zh/guide/install-proxmox.md` with the
Proxmox VE version you used.

## Open the pull request against DevScripts

New scripts go to <https://github.com/community-scripts/DevScripts> first, never
directly to `community-scripts/ProxmoxVE`. Their maintainers move a script to
ProxmoxVE after it has been tested there.

- [ ] Fork `community-scripts/DevScripts` and create a branch.
- [ ] Copy the three files from `community/`:
      `community/ct/omniviewplus.sh` to `ct/`,
      `community/install/omniviewplus-install.sh` to `install/`,
      `community/json/omniviewplus.json` to `json/`.
      Line 2 of the ct script already points at DevScripts; do not change it.
- [ ] Set `date_created` in the JSON file to today's date.
- [ ] Test the fork exactly as their guide describes
      (<https://github.com/community-scripts/DevScripts/blob/main/docs/guides/source-origin.md>):

      ```sh
      export COMMUNITY_SCRIPTS_URL=https://raw.githubusercontent.com/<you>/DevScripts/<branch>
      bash -c "$(curl -fsSL "$COMMUNITY_SCRIPTS_URL/ct/omniviewplus.sh")"
      ```

- [ ] Open the pull request and fill in their template. Nothing outside its sections.
      Description, two to five sentences. Say:
      - what OmniViewPlus is (one sentence);
      - that the steps come from the upstream `deploy/Dockerfile.hub`: one prebuilt Go
        binary, no runtime, no database server;
      - that the update has no `create_backup` because data (`/opt/ovp-hub/data`) and
        configuration (`/opt/ovp-hub/.env`) are kept with `CLEAN_INSTALL_KEEP`;
      - that `var_arm64` is `yes` because `linux_arm64` release archives are published;
      - how you tested it (Proxmox VE version, fresh install and update).
- [ ] Their template asks whether an AI tool was used. These scripts were drafted
      with one. Tick "AI was used", name the model and reasoning level, and confirm
      that you reviewed the scripts against `AGENTS.md` yourself.
- [ ] Their CI builds the container on Proxmox VE and Incus and posts a comment.
      Fix what it reports by editing the files, not by regenerating them.

## Keeping the copies in step

After the pull request is merged, both versions stay. When you change the
container defaults, the ports or the paths of one, change the other in the
same week; `test.sh` checks that both use the same CPU, memory, disk and
Debian version. Changes the community maintainers make to their copy flow
back into `community/`.
