# Not for direct use: the copy for community-scripts

These files are the OmniViewPlus script as it is submitted to the
[community-scripts](https://community-scripts.org) project. They follow that project's
conventions and are only meant to be copied into a fork of
`community-scripts/DevScripts` (see `../SUBMITTING.md`).

Do not run them from this repository:

- They do **not verify signatures**. The hub archive is downloaded with
  `fetch_and_deploy_gh_release`, over HTTPS only, without checking `SHA256SUMS.sig`.
- `ct/omniviewplus.sh` loads the community-scripts engine and the install script from
  the `main` branches of the community repositories when it runs.

To install the hub in a Proxmox VE container, use the verified script of this
repository, `../omniviewplus-lxc.sh`, taken from a release tag. It checks the
release signature before it creates a container. `../SUBMITTING.md` lists every
difference between the two versions.
