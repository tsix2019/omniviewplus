---
title: REST API
aside: false
outline: false
---

# REST API

Everything the web panel does goes through the hub's REST API, and you can use the same API from your own scripts. The reference below is generated from the OpenAPI description in the repository, [`proto/openapi.yaml`](https://github.com/tsix2019/omniviewplus/blob/main/proto/openapi.yaml), which is the single source of truth for the API.

## Basics

- All paths start with `/api/v1` on your hub, for example `https://mon.example.com/api/v1/overview`. The liveness check `/healthz` is the one exception.
- Requests and responses are JSON.
- Authenticate with an API token: create one under **Account** in the panel and send it as `Authorization: Bearer ovp_pat_…`. A token with the `read` scope can only make `GET` requests; a `write` token can do whatever its owner's role allows.
- Errors have the form `{"error": {"code": "not_found", "message": "…"}}`.
- List endpoints accept `?limit=` (default 50, maximum 200) and `?cursor=`, and return `{"items": [...], "next_cursor": "…"}`.

```sh
curl -H "Authorization: Bearer $OVP_API_TOKEN" https://mon.example.com/api/v1/overview
```

## Reference

<ApiReference />
