# Dashboards

A dashboard is a grid of widgets: charts, single values, device or probe lists, alert lists and notes. Every signed-in user, viewers included, can build their own.

## In the panel

Open **Dashboards** in the side navigation (`/dashboards`); on a narrow screen, where the side navigation is hidden, use the **Dashboards** button at the top of the **Board** page (`/board`). The list shows the dashboards you can see; **New dashboard** asks for a name and whether to share it, then opens the empty dashboard. Each dashboard has its own page, `/dashboards/<id>`. **Edit** (shown to the owner and administrators) lets you rename it, share or unshare it, add widgets, drag and resize them on the grid and set each widget's options; **Save** stores the whole dashboard at once, and leaving with unsaved changes asks first. The widgets refresh themselves while the page is open, about once a minute, less often for long chart ranges. Below 720 px the widgets are stacked in one column and the dashboard cannot be edited.

The **Board** page (`/board`), which compares one metric across devices, and the `chart` widgets read the history in pages of 300 series and show at most 3000 series. When there are more, they show the first 3000, ordered by device id, with the note "Showing the first 3000 series; narrow the devices to see the rest." Before v0.4 the board refused to show more than 300 series at all. If a later page fails to load, the board keeps the series it already has and shows the error as well.

## REST API

Scripts use the REST API; every route needs at least the viewer role, and who may see or change a dashboard is decided per dashboard (below). Changes are written to the audit log.

| Request | What it does |
|---|---|
| `GET /api/v1/dashboards` | The dashboards you can see. The list is not paginated, so `next_cursor` is always `null` |
| `POST /api/v1/dashboards` | Creates a dashboard that you own |
| `GET /api/v1/dashboards/{id}` | One dashboard |
| `PUT /api/v1/dashboards/{id}` | Replaces its name, sharing and layout |
| `DELETE /api/v1/dashboards/{id}` | Deletes it |

The request body is `{"name": "...", "shared": false, "layout": {...}}`. `name` has 1 to 80 characters. The answer adds `id`, `owner_id`, `owner_name`, `can_edit`, `created_at` and `updated_at`.

## Owners and sharing

- You see the dashboards you own and every dashboard marked `shared`. An administrator sees all of them.
- Only the owner and administrators can change or delete a dashboard. Any owner may share their own.
- A dashboard you cannot see answers `404`, as if it did not exist; one you can see but not change answers `403`.
- Deleting a user also deletes every dashboard that user owns, shared ones included.
- Each user can own at most 50 dashboards. One more gets `409` with the code `limit_reached`.
- A `read`-scope API token reads with its user's role, so an administrator's read token sees every dashboard. It can never change one: `can_edit` is always `false` for it, and its writes are refused with `403` `read_only_token`.

## Layout

```json
{
  "cols": 12,
  "widgets": [
    {"id": "cpu", "x": 0, "y": 0, "w": 6, "h": 4, "type": "chart", "title": "CPU",
     "options": {"devices": [1, 2], "metric": "cpu.usage", "label": "", "range": "24h", "stat": "avg"}},
    {"id": "notes", "x": 6, "y": 0, "w": 6, "h": 4, "type": "text", "title": "",
     "options": {"text": "On call: see the wiki."}}
  ]
}
```

- `cols` is 1 to 24. A dashboard has at most 40 widgets.
- `id` is 1 to 32 letters, digits, `_` or `-`, unique within the dashboard.
- `x` and `y` are 0 or more, `y` at most 1000; `w` is at least 1 and `x + w` may not exceed `cols`; `h` is 1 to 50. Widgets may overlap; the hub does not check.
- `title` has at most 100 characters and may be empty.
- Unknown fields are refused with `400`, in the widgets and in their options.

| `type` | `options` |
|---|---|
| `chart` | `devices`: 1 to 20 device ids. `metric`: a metric name such as `cpu.usage`. `label`: the series label, empty for the total or unlabelled series (at most 128 characters). `range`: `1h`, `6h`, `24h`, `7d`, `30d` or `1y`. `stat`: `avg` or `max` |
| `stat` | `device`, `metric` and `label`: one value |
| `status_list` | `group`: a device group name, empty for all groups (at most 64 characters). `show`: `devices` or `probes` |
| `alert_list` | `state`: `firing`, `resolved` or `all`. `limit`: 1 to 50 |
| `text` | `text`: plain text, at most 4000 characters, line breaks kept |

Names, titles, labels, group names and the text are cleaned of control and bidi characters before their length is checked, because a shared dashboard is shown to every user.

## Deleted devices

The hub does not check that the devices a widget names exist, and deleting a device does not change any dashboard: widgets keep the ids of deleted devices. The panel shows such a device as `#<id> (deleted)`: a chart lists the deleted devices under the chart, a single value says the device no longer exists, and the widget's settings keep the id checked or selected until you remove it. A device added later can get the id of a deleted one, and such a widget then shows the new device. Dashboards are internal, and every user can see every device anyway, so this shows nothing new, but after deleting a device, update the widgets that named it.
