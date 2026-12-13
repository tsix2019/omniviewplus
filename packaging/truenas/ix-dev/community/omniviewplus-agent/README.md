# OmniViewPlus Agent

[OmniViewPlus](https://github.com/tsix2019/omniviewplus) is a lightweight self-hosted server monitor.
The agent sends the metrics of this system to an OmniViewPlus hub. It runs as user 10001,
not privileged, with the host network and PID namespace and read-only access to `/proc`,
`/sys` and `/etc/os-release`.

In the panel of the hub, Settings, Devices, Add device gives a device token; New enrollment
token gives an enrollment token for several machines. Enter one of them with the hub address.

What this catalog app reports: CPU, memory, network, disk I/O (read and
write rates per disk) and sensors of the host, and containers if Monitor Containers is on.

What it does not report:

- **Disk usage (space used and free) is not reported at all.** Catalog apps cannot mount the
  host's root file system, and without it the agent could only measure the container's own
  file system, which it would show under the host's mount points. So the disk usage collector
  is turned off (`OVP_COLLECTORS=all,-disk`). Disk usage alerts do not fire for this device.
- SMART data and ZFS pools: the container has no `smartctl` or `zpool`.

For disk usage, install the agent with "Install via YAML" instead, which mounts the host's
root file system read-only: https://tsix2019.github.io/omniviewplus/guide/install-truenas

Monitor Containers mounts the Docker socket. It is off by default: whoever can use the
Docker socket controls the host, so it makes the agent container root-equivalent on the host.
