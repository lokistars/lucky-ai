# 0008 SSE 鉴权接受查询参数 JWT

- 严重度：中
- 来源：标记为 Excuse 的注释（已删除）
- 涉及：backend/internal/server/admin_auth.go（adminEventAuthMiddleware）

## 现状

为了兼容不支持自定义头的非浏览器 EventSource 客户端，SSE 中间件除了 Authorization 头与
登录时的 HttpOnly cookie 外，还接受 ?token=<jwt> 查询参数。

## 问题

JWT 出现在 URL 中，可能进入访问日志、浏览器历史、Referer 或被代理缓存，增加凭据泄露面；
且与“JSON API 只认 Authorization 头、cookie 仅限 SSE”的边界相比更宽松。

## 建议修复

- 浏览器端统一依赖登录下发的 HttpOnly cookie（或评估 fetch + ReadableStream 替代 EventSource）。
- 非浏览器客户端强制使用 Authorization 头；若暂保留 query 回退，至少加短时效一次性 ticket
  或严格限制仅 /admin/usage/concurrency/stream 且不记录 query 日志。
