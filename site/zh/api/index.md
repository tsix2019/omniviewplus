---
title: REST 接口
aside: false
outline: false
---

# REST 接口

网页面板的全部操作都通过服务端的 REST 接口完成，你也可以在自己的脚本中使用同一套接口。下面的参考内容由仓库中的 OpenAPI 描述 [`proto/openapi.yaml`](https://github.com/tsix2019/omniviewplus/blob/main/proto/openapi.yaml) 生成，它是接口的唯一来源。接口的字段说明为英文。

## 基本约定

- 所有路径都以服务端上的 `/api/v1` 开头，例如 `https://mon.example.com/api/v1/overview`。唯一的例外是存活检查 `/healthz`。
- 供 AI 助手使用的只读 MCP 接入地址 `/mcp` 不属于这套接口，也不在下面的参考里，见 [MCP 服务](/zh/guide/mcp)。它的管理员开关是 REST 接口 `GET /api/v1/system/mcp` / `PUT /api/v1/system/mcp`。
- 请求和响应均为 JSON。
- 使用 API 令牌认证：在面板的**账户**页创建令牌，以 `Authorization: Bearer ovp_pat_…` 请求头发送。手机 App 使用手机令牌 `ovp_mob_…`，权限等同所属用户；小组件令牌 `ovp_wgt_…` 只能用于 `GET /api/v1/mobile/summary`。`read` 范围的令牌只能发 `GET` 请求；`write` 范围的令牌可以执行其所属用户的角色允许的全部操作。
- 错误格式为 `{"error": {"code": "not_found", "message": "…"}}`。
- 列表接口接受 `?limit=`（默认 50，最大 200）和 `?cursor=`，返回 `{"items": [...], "next_cursor": "…"}`。
- 路径中的数字 id 写成普通的十进制数：`/api/v1/devices/5`。同一个数的其他写法，例如 `+5`、`05` 或 `007`，都不是 id，所有路由都对它们返回 `404`；状态页徽章的文件名也是如此（`7.svg`，而不是 `07.svg`）。
- `GET /api/v1/metrics`（多台设备同一指标的历史）按序列分页：每页最多 300 条序列，按设备、指标、标签排序。保持其他参数不变，把响应中的 `next_cursor` 作为 `cursor` 再次请求，直到 `next_cursor` 为 `null`。格式不对的游标会被拒绝，返回 `400` `bad_request`。v0.4 之前，这个接口对超过 300 条序列的查询返回 `400`；依赖这一点的脚本现在需要跟随 `next_cursor`。单台设备的接口 `GET /api/v1/devices/{id}/metrics` 不分页：它忽略 `cursor`，超过 300 条序列时仍返回 `400`，其 `next_cursor` 恒为 `null`。

```sh
curl -H "Authorization: Bearer $OVP_API_TOKEN" https://mon.example.com/api/v1/overview
```

## 接口参考

<ApiReference />
