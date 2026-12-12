# 看板

看板是由组件排成的网格：图表、单个数值、设备或探测列表、告警列表和备注。每个登录用户（包括 viewer）都可以建自己的看板。

面板目前还没有看板编辑器，请使用 REST API。所有路由最低需要 viewer 角色，谁能查看或修改某个看板按看板逐个判断（见下文）。修改会写入审计日志。

| 请求 | 作用 |
|---|---|
| `GET /api/v1/dashboards` | 你能看到的看板。列表不分页，`next_cursor` 恒为 `null` |
| `POST /api/v1/dashboards` | 新建一个归你所有的看板 |
| `GET /api/v1/dashboards/{id}` | 单个看板 |
| `PUT /api/v1/dashboards/{id}` | 替换它的名称、共享设置和布局 |
| `DELETE /api/v1/dashboards/{id}` | 删除它 |

请求体是 `{"name": "...", "shared": false, "layout": {...}}`。`name` 为 1 到 80 个字符。响应还带有 `id`、`owner_id`、`owner_name`、`can_edit`、`created_at` 和 `updated_at`。

## 所有者与共享

- 你能看到自己的看板和所有标记为 `shared` 的看板。管理员能看到全部看板。
- 只有所有者和管理员可以修改或删除看板。任何所有者都可以共享自己的看板。
- 看不到的看板返回 `404`，就像它不存在一样；看得到但不能修改的返回 `403`。
- 删除用户时，该用户拥有的所有看板（包括共享的）一并删除。
- 每个用户最多拥有 50 个看板，超出时返回 `409`，错误码 `limit_reached`。
- `read` 范围的 API 令牌按其所属用户的角色读取，所以管理员的只读令牌能看到全部看板。它永远不能修改看板：对它而言 `can_edit` 恒为 `false`，写请求返回 `403` `read_only_token`。

## 布局

```json
{
  "cols": 12,
  "widgets": [
    {"id": "cpu", "x": 0, "y": 0, "w": 6, "h": 4, "type": "chart", "title": "CPU",
     "options": {"devices": [1, 2], "metric": "cpu.usage", "label": "", "range": "24h", "stat": "avg"}},
    {"id": "notes", "x": 6, "y": 0, "w": 6, "h": 4, "type": "text", "title": "",
     "options": {"text": "值班安排见 wiki。"}}
  ]
}
```

- `cols` 为 1 到 24。一个看板最多 40 个组件。
- `id` 为 1 到 32 个字母、数字、`_` 或 `-`，在看板内唯一。
- `x`、`y` 不小于 0，`y` 不超过 1000；`w` 至少为 1，且 `x + w` 不能超过 `cols`；`h` 为 1 到 50。组件可以重叠，服务端不检查。
- `title` 最多 100 个字符，可以为空。
- 组件和 `options` 中的未知字段一律以 `400` 拒绝。

| `type` | `options` |
|---|---|
| `chart` | `devices`：1 到 20 个设备 ID。`metric`：指标名，例如 `cpu.usage`。`label`：序列标签，为空表示总量或不带标签的序列（最多 128 个字符）。`range`：`1h`、`6h`、`24h`、`7d`、`30d` 或 `1y`。`stat`：`avg` 或 `max` |
| `stat` | `device`、`metric` 和 `label`：一个数值 |
| `status_list` | `group`：设备分组名，为空表示全部分组（最多 64 个字符）。`show`：`devices` 或 `probes` |
| `alert_list` | `state`：`firing`、`resolved` 或 `all`。`limit`：1 到 50 |
| `text` | `text`：纯文本，最多 4000 个字符，保留换行 |

名称、标题、标签、分组名和文本在检查长度之前会去掉控制字符和双向文本控制字符，因为共享的看板会展示给每个用户。

## 已删除的设备 {#deleted-devices}

服务端不检查组件引用的设备是否存在，删除设备也不会改动任何看板：组件保留已删除设备的 ID。之后新添加的设备可能分到已删除设备的 ID，这样的组件随即显示新设备。看板只在内部使用，而且每个用户本来就能看到所有设备，所以这不会泄露新的信息；但删除设备后，请修改引用过它的组件。
