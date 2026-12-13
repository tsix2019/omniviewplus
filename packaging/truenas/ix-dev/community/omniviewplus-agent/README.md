# OmniViewPlus Agent

[OmniViewPlus](https://github.com/tsix2019/omniviewplus) is a lightweight self-hosted server monitor.
The agent sends the metrics of this system to an OmniViewPlus hub. It runs as user 10001,
not privileged, with the host network and PID namespace and read-only access to `/proc`,
`/sys` and `/etc/os-release`.

In the panel of the hub, Settings, Devices, Add device gives a device token; New enrollment
token gives an enrollment token for several machines. Enter one of them with the hub address.

Catalog apps cannot mount the root file system of the host, so the disk usage of the host's
file systems is incomplete: only paths added under Additional Storage (with the same path
inside the container) are reported. SMART data and ZFS pools are not reported in the
container. For every metric the container can read, install the agent with
"Install via YAML" instead: https://tsix2019.github.io/omniviewplus/guide/install-truenas

Monitor Containers mounts the Docker socket. It is off by default: whoever can use the
Docker socket controls the host, so it makes the agent container root-equivalent on the host.
