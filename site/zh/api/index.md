---
title: REST 接口
aside: false
outline: false
---

# REST 接口

网页面板的全部操作都通过服务端的 REST 接口完成，你也可以在自己的脚本中使用同一套接口。下面的参考内容由仓库中的 OpenAPI 描述 [`proto/openapi.yaml`](https://github.com/tsix2019/omniviewplus/blob/main/proto/openapi.yaml) 生成，它是接口的唯一来源。接口的字段说明为英文。

## 基本约定

- 所有路径都以服务端上的 `/api/v1` 开头，例如 `https://mon.example.com/api/v1/overview`。唯一的例外是存活检查 `/healthz`。
- 请求和响应均为 JSON。
- 使用 API 令牌认证：在面板的**账户**页创建令牌，以 `Authorization: Bearer ovp_pat_…` 请求头发送。`read` 范围的令牌只能发 `GET` 请求；`write` 范围的令牌可以执行其所属用户的角色允许的全部操作。
- 错误格式为 `{"error": {"code": "not_found", "message": "…"}}`。
- 列表接口接受 `?limit=`（默认 50，最大 200）和 `?cursor=`，返回 `{"items": [...], "next_cursor": "…"}`。

```sh
curl -H "Authorization: Bearer $OVP_API_TOKEN" https://mon.example.com/api/v1/overview
```

## 接口参考

<ApiReference />
