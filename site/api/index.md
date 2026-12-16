---
title: REST API
aside: false
outline: false
---

# REST API

Everything the web panel does goes through the hub's REST API, and you can use the same API from your own scripts. The reference below is generated from the OpenAPI description in the repository, [`proto/openapi.yaml`](https://github.com/tsix2019/omniviewplus/blob/main/proto/openapi.yaml), which is the single source of truth for the API.

## Basics

- All paths start with `/api/v1` on your hub, for example `https://mon.example.com/api/v1/overview`. The liveness check `/healthz` is the one exception.
- The read-only MCP endpoint `/mcp` for AI assistants is not part of this API and is not in the reference below; see [MCP server](/guide/mcp). Its admin switch is the REST route `GET /api/v1/system/mcp` / `PUT /api/v1/system/mcp`.
- Requests and responses are JSON.
- Authenticate with an API token: create one under **Account** in the panel and send it as `Authorization: Bearer ovp_pat_…`. The phone app uses a phone token, `ovp_mob_…`, which has the rights of its user; a widget token, `ovp_wgt_…`, only opens `GET /api/v1/mobile/summary`. A token with the `read` scope can only make `GET` requests; a `write` token can do whatever its owner's role allows.
- Errors have the form `{"error": {"code": "not_found", "message": "…"}}`.
- List endpoints accept `?limit=` (default 50, maximum 200) and `?cursor=`, and return `{"items": [...], "next_cursor": "…"}`.
- Numeric ids in paths are written as plain decimal numbers: `/api/v1/devices/5`. Other spellings of the same number, such as `+5`, `05` or `007`, are not ids, and every route answers them with `404`; the same holds for the badge file names of status pages (`7.svg`, not `07.svg`).
- `GET /api/v1/metrics`, the history of one metric across devices, is paged by series: at most 300 series per page, ordered by device, metric and label. Repeat the request with the other parameters unchanged and `cursor` set to the answer's `next_cursor` until `next_cursor` is `null`. A malformed cursor is refused with `400` `bad_request`. Before v0.4 the route refused queries over 300 series with `400`; scripts that relied on that must follow `next_cursor` now. The per-device route `GET /api/v1/devices/{id}/metrics` does not page: it ignores `cursor`, still refuses more than 300 series with `400`, and its `next_cursor` is always `null`.

```sh
curl -H "Authorization: Bearer $OVP_API_TOKEN" https://mon.example.com/api/v1/overview
```

## Reference

<ApiReference />
