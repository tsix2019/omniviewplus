# Quick start

This page takes you from nothing to a monitored machine with a working alert channel. It uses Docker for the hub because that is the shortest path; the [script install](/guide/install-script) page covers running the hub as a plain binary.

## How the pieces fit

- The **hub** (`ovp-hub`) is the central server. It stores the data in SQLite, evaluates alerts, sends notifications and serves the web panel. It listens on port `4399`.
- The **agent** (`ovp-agent`) runs on every machine you want to monitor. It opens an outbound WebSocket connection to the hub and listens on no port itself, unless you turn on its optional local Prometheus endpoint.
- The **web panel** is built into the hub. There is nothing else to deploy.

## What you need

- One machine for the hub: Linux, Windows or macOS, or anything that runs Docker.
- The hub's port `4399` must be reachable from your browser and from every agent.
- One or more machines to monitor. See the supported platforms on the [home page](/).

## 1. Start the hub

```sh
docker run -d --name ovp-hub --restart unless-stopped \
  -p 4399:4399 \
  -v ovp-hub-data:/data \
  ghcr.io/tsix2019/omniviewplus-hub:latest
```

All data lives in the `/data` volume. For a Compose file and the available settings see [Install with Docker](/guide/install-docker).

## 2. Create the admin account

Open `http://<hub address>:4399` in a browser. On a fresh installation the panel shows a setup wizard that creates the first administrator. Passwords need at least 10 characters. The user names `agent`, `system` and `cli` are reserved and cannot be used.

The wizard also asks for a one-time **setup code**, so that only someone with access to the hub's machine can create the administrator. While no administrator exists, the hub prints the code to its log when it starts (a warning that contains `setup_code=`) and writes it to the file `setup-code` in its data directory. With the Docker command above:

```sh
docker logs ovp-hub
docker exec ovp-hub cat /data/setup-code
```

For a hub installed with the script, run `journalctl -u ovp-hub` or `sudo cat /var/lib/ovp-hub/setup-code`. On Windows the file is `%ProgramData%\OmniViewPlus\hub\setup-code`. The code may be typed in lower case and without the dashes. Every restart of the hub makes a new code, and the file is deleted once the administrator exists. Wrong codes count as failed sign-ins of your IP address: after five within 15 minutes, the address is locked for 15 minutes.

The wizard is available only while no user exists. After that, more users are created by an administrator under **Settings → Users**.

## 3. Add a device

1. In the panel go to **Settings → Devices** and click **Add device**.
2. Give the device a name. The panel shows an install command that contains your hub address and a one-time device token:

   ```sh
   curl -fsSL https://mon.example.com/install.sh | sh -s -- --hub https://mon.example.com --token <token>
   ```

3. Run the command as root on the machine you want to monitor. The script downloads the agent, verifies its checksum, installs it and registers it as a system service. Where the files go is listed on the [script install](/guide/install-script) page.

   A token on the command line can be seen by other users in the process list while the script runs. The [script install](/guide/install-script#keeping-a-token-out-of-the-process-list) page shows how to pass it through the environment instead.
4. The device should appear as online on the **Overview** page within about 30 seconds.

The token is displayed only once. If you lose it, click **New token** for that device in **Settings → Devices** and run the new command. The old token stops working at once.

For Windows the dialog gives you a PowerShell command instead. Details are on the [script install](/guide/install-script) page.

::: tip Many machines, one command
Click **New enrollment token** under **Settings → Devices** and use the same command on every machine. Each machine registers itself on first contact and receives its own device token. Running the command again on the same machine does not create a duplicate: the hub recognises the machine and gives its existing device a new device token. That needs a token that is still valid (not expired, uses left) and belongs to the device's group, and it takes one use of the token like a new machine does. Otherwise the agent is refused as with an invalid token.
:::

## 4. Get notified

A fresh installation already has default alert rules: device offline, high CPU, high memory, disk almost full and probe failure, plus rules for traffic quotas and service expiry, SMART health, degraded storage pools, failed system services and high temperatures (see [Alerts and notifications](/guide/alerts)). They do nothing visible until at least one notification channel exists.

1. Go to **Settings → Channels** and click **New channel**. Add a channel, for example Telegram, ntfy or email.
2. Click **Send test** to send a test message.

Rules, thresholds and all thirteen channel types are described in [Alerts and notifications](/guide/alerts).

## Next steps

- Put the hub behind HTTPS. Behind a reverse proxy you must set `OVP_PUBLIC_URL` (so that install commands and notification links use the public address) and `OVP_TRUSTED_PROXIES`. See [Hub configuration](/reference/hub-config) and the [reverse proxy notes](/guide/install-docker#behind-a-reverse-proxy).
- Add probes to watch services: on the **Probes** page, or in the **Probes** section of a device page. Besides HTTP, TCP and process checks there are ICMP, DNS, TLS certificate, container, multistep, domain expiry and heartbeat probes, and the hub can run several kinds itself; see [Probes](/guide/alerts#probes).
- Turn on two-step verification for your account under **Account**.
- Read how [update checks](/guide/update-checks) work and how to turn them off.
