# Status pages

A status page shows the state of devices and probes you choose to the public, without a login: a status for each item, its uptime over 24 hours, 7 days and 30 days, a bar for each of the last 30 days, and the incidents you post. Each item appears only under the public name you give it.

## In the panel

Operators and administrators manage status pages under **Settings → Status pages** (`/settings/status-pages`); viewers do not see this section. The list shows each page's public address, which is a link once the page is published (a draft's address is shown as text, because it answers `404`), its custom domain and its number of items. **New status page** and **Edit** open a form for the title, address, description, custom domain, theme, publishing and the items: add devices, probes (agent probes are listed as `device / probe`, probes run by the hub by their name) and headings, give each a public name and move them up or down. **Incidents** opens the incidents of a page: post an update, edit or delete one, and load older ones. The panel checks the same limits as the hub before it saves, and explains a taken address or domain and the limit of 50 pages.

## REST API

Scripts use the REST API. Every management route needs the operator role (viewers cannot see the configuration) and changes are written to the audit log:

| Request | What it does |
|---|---|
| `GET /api/v1/status-pages` | Every status page with its full configuration. There are at most 50, so the list is not paginated |
| `POST /api/v1/status-pages` | Creates a page |
| `PUT /api/v1/status-pages/{id}` | Replaces a page |
| `DELETE /api/v1/status-pages/{id}` | Deletes a page and its incidents |
| `GET /api/v1/status-pages/{id}/incidents` | The page's incidents, newest first (`limit` 1 to 200, default 50, and `cursor`) |
| `POST /api/v1/status-pages/{id}/incidents` | Posts an incident |
| `PUT /api/v1/status-incidents/{id}` | Changes an incident |
| `DELETE /api/v1/status-incidents/{id}` | Deletes an incident |

## Pages and items

| Field | Meaning |
|---|---|
| `slug` | 1 to 40 characters `a`–`z`, `0`–`9` and `-`, unique. The page's address is `/status/<slug>` |
| `title` | 1 to 100 characters |
| `description` | Plain text, at most 2000 characters; line breaks are kept |
| `domain` | Optional custom domain, see [Custom domains](#custom-domains). Empty for none |
| `published` | Only a published page is public. An unpublished page is `404` everywhere |
| `theme` | `auto` (the default), `light` or `dark` |
| `items` | At most 100 entries `{"type": ..., "id": ..., "name": ...}` |

An item's `type` is `device`, `probe` or `heading`. `id` is the device or probe id; a heading has no id and stores `0`. The device or probe must exist when the page is saved, or the request gets `400`. `name` is required (1 to 80 characters) and is the only name the public sees: the page never falls back to a device's name or host name, or to a probe's name or target. Probes the hub runs itself can be items too.

Titles, names and texts are cleaned of control and bidi characters before their length is checked.

## What the public sees

Every status page has three public addresses. They need no login, and an unpublished page and a page that does not exist give the same `404`:

| Address | Content |
|---|---|
| `/status/<slug>` | The page in the browser |
| `/api/v1/public/status/<slug>` | The page as JSON |
| `/api/v1/public/status/<slug>/badge/<index>.svg` | A badge for one item, see [Badges](#badges) |

The JSON holds the page's title, description and theme, an overall status, and for each item its public name, type, status, the three uptimes and the 30-day history, followed by the newest 20 incidents (title, status, text and times). It never contains ids, host names, addresses, probe targets, metric values or alert texts.

The page in the browser is a small app of its own: it loads only the page's JSON from `/api/v1/public/status/<slug>`, never the panel, its sign-in or any other API, and sends no cookie. It refreshes every minute while the tab is visible, follows the page's theme, and picks English or Chinese from the browser's language. After a `429` it waits as long as `Retry-After` says before it tries again.

The hub builds a page at most once every 30 seconds and rebuilds it at once after a change through the management routes. Responses carry `Cache-Control: public, max-age=30`, so browsers and CDNs may keep showing the old state, or a page you just unpublished, for up to 30 seconds.

### Status

| Item | Status |
|---|---|
| Device | `unknown` if it has never connected. `down` while its offline alert is firing, or when its agent is not connected and it has not reported for 5 minutes. Otherwise `up` |
| Probe | `unknown` if it is disabled or has no result yet. `up` if its last result succeeded. `down` if it failed and its probe alert is firing, `degraded` if it failed but no alert is firing (yet) |
| Heading | Always `unknown`; headings do not count towards the overall status |

A probe run by an agent gets new results only while that agent is connected. While the agent is offline, the probe keeps showing its last status, which may be stale; put the device on the page as well to show that it is down.

The overall status is `unknown` when no item has a known status, `down` when every item with a known status is down, `degraded` when at least one is down or degraded, and `up` otherwise.

### Uptime

Uptime is a percentage with two decimals, rounded down, so a device that was down for a moment shows 99.99, not 100. It is `null` when there is no data. The history has 30 entries, one per UTC day, oldest first; the last one is today so far.

- **Devices.** Uptime is computed from offline alerts: the time from an offline alert firing to its recovery counts as down, everything else as up. That includes the time the hub itself was not running, when no alert can fire, and the time between adding the device and its first connection. The window never starts before the device was added, and a device that has never connected has no uptime. The default offline rule fires 90 seconds after the last report, so outages shorter than that do not count and every outage counts about 90 seconds short. If the offline rule is disabled or does not cover the device, its uptime stays at 100% even while its status shows `down`. Resolved alerts are kept for `OVP_RETENTION_ALERTS` (90 days by default); with less than 30 days, the 30-day uptime is too high.
- **Probes.** Uptime is the share of successful checks in the hourly aggregates. The current hour is not counted yet, so a new probe shows `null` until its first full hour.
- **Silences and maintenance windows** stop notifications, not alerts. A device or probe that is down during a maintenance window is down on the status page too, and its uptime drops; post an incident to explain it.

## Incidents

An incident has a `title` (1 to 200 characters), a `status` (`investigating`, `identified`, `monitoring` or `resolved`) and a `body` (plain text, at most 10000 characters, line breaks kept). The public page shows the newest 20, without their ids.

## Badges

`/api/v1/public/status/<slug>/badge/<index>.svg` is an SVG image with an item's public name and status, for a README or another web page:

```md
![API status](https://status.example.com/api/v1/public/status/main/badge/1.svg)
```

`<index>` is the item's position in the page's `items`, counting from 0; headings count too. A heading or an index past the end gives `404`. A badge loads nothing and runs nothing: it is sent with `Content-Security-Policy: default-src 'none'; style-src 'unsafe-inline'`.

## Rate limit

The JSON and the badges are limited to 60 requests a minute per client; IPv6 clients are counted per /64 network, so addresses from one network share a budget. A client over the limit gets `429` with the code `rate_limited` and a `Retry-After` header. The page itself and the web panel's static files are not limited.

The hub tracks at most 10,000 clients at a time. When that table is full, further new clients are let through without being counted, so that a flood of addresses cannot lock every visitor out. Letting them through is cheap: a page comes from the 30-second cache, and an unknown one costs a single indexed lookup.

The client address is the address of the connection. Behind a reverse proxy or CDN, set [`OVP_TRUSTED_PROXIES`](/reference/hub-config) to the proxy's addresses: the hub then takes the client from `X-Forwarded-For`. Without it every visitor has the proxy's address and all of them share one budget of 60 requests a minute, so the page answers `429` to everyone exactly when an outage brings visitors. `X-Forwarded-For` from any other peer is ignored.

## Custom domains

A page with a `domain`, such as `status.example.com`, is served on that host name as a site of its own. On that host:

- `/` and `/status/<slug>` show the page, and its JSON and badges are available;
- the static files of the web build (not `.html` files) are served, as the page needs them;
- everything else is `404`: the panel, the sign-in page, the rest of the API, `/ws/agent`, `/dl/`, the install scripts and the other status pages. Only `GET` and `HEAD` are answered;
- while the page is not published, the whole host is `404`.

Binding a domain turns that host into a status-only site, so the domain must be a host name that is not used for anything else:

- a host name only, without scheme or port, at most 253 characters; it is stored in lower case. An IP address is refused;
- not the host name you are using to reach the panel when you save the page, and not the host of [`OVP_PUBLIC_URL`](/reference/hub-config): agents, install scripts and push probes use that address, and they would all get `404`;
- one page per domain.

The hub recognises the domain by the `Host` header alone, ignoring case, the port and a trailing dot; it never reads `X-Forwarded-Host`. A reverse proxy in front of the hub must pass `Host` unchanged, as the example nginx configuration does (`proxy_set_header Host $host`), and HTTPS for the custom domain is up to the proxy (or, when the hub serves HTTPS itself, its certificate must cover the name). In an absolute-form request line (`GET http://host/path HTTP/1.1`) the host in the URL counts instead of the `Host` header, as HTTP requires. The table of domains is loaded when the hub starts, refreshed every 30 seconds and reloaded at once after a change.

The isolation separates browser origins: on the custom domain no page of the panel runs and the hub sets no cookie. It is not access control. Anyone who can reach the hub's address can send another `Host` header and reach the panel, so protect the panel as usual. `/status/<slug>` on the panel's own host is served from the panel's origin, next to the session of anyone signed in there; a custom domain keeps the public page apart. Status pages cannot be shown in a frame (`X-Frame-Options: DENY`); badges are images and embed anywhere.

## Deleting devices and probes

Device and probe ids can be reused: after the newest device is deleted, the next device added gets its id. So that a page never shows a device that was not chosen for it:

- deleting a device removes the items of that device and of its probes from every status page, and deletes the alert rules scoped to that device;
- deleting a probe removes its items from every status page and resolves its alert.

An edit form that was opened before the deletion still holds the old items, and saving it puts them back; if a new device or probe has taken the id by then, the page shows it under the old public name. Reload the status page settings after deleting devices or probes.

Dashboards keep the ids of deleted devices; see [Dashboards](/guide/dashboards#deleted-devices).

## After upgrading from a development build {#after-upgrading}

This applies only to a hub that ran a development build before v0.4.0, the first public release. A browser that used the panel of such a build has a service worker that answers every page of the panel's host with the cached panel. The first time such a browser opens `/status/<slug>` on the panel's host after the upgrade, it may show the panel (or its sign-in page) instead of the status page. The browser loads the new service worker during that visit, so a reload shows the status page. Custom domains are not affected.
