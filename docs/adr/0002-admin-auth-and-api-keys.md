# 0002 管理台鉴权与下游 API Key

## 决定

### 管理台登录

- 固定账号 lucky，不可配置。密码来自环境变量 LUCKY_ADMIN_PASSWORD，回退 ADMIN_PASSWORD；
  都未设置时启动随机生成 8 位字母+数字（至少一字母一数字）并在 WARN 日志打印一次。
  密码只在启动时读取一次。
- JWT 为 HS256，issuer=lucky-ai，sub=lucky，默认有效期 72 小时（3 天）。
  签名密钥来自 LUCKY_JWT_SECRET，回退 JWT_SECRET，先做 SHA-256 得到固定 32 字节 HMAC key，
  因而任意长度/格式的密钥都可用；未设置时每进程随机生成 32 字节，重启后旧 token 全部失效。
- 注销把 jti 放入内存吊销表直到过期并清 cookie；内存表在进程重启后丢失，旧 token 在过期前
  理论上仍可用（若签名密钥固定）。
- 登录响应返回 token 与 expires_at，同时下发 HttpOnly、SameSite=Lax 的 cookie
  lucky_admin_token，Secure 取决于 TLS 或 X-Forwarded-Proto: https，MaxAge 等于 JWT TTL；
  响应带 Cache-Control: no-store。
- 账号/密码比较用 SHA-256 后常量时间比较；错误统一返回 401 通用提示，不区分账号或密码错。

### 鉴权中间件差异

- JSON 管理接口只认 Authorization: Bearer <jwt>；cookie 不能用于普通 JSON API。
- SSE 流（并发度快照）因为 EventSource 不能自定义头，走单独的中间件：接受 Bearer 头、
  登录下发的 HttpOnly cookie，以及 token 查询参数作为非浏览器客户端回退。
  查询参数 token 可能出现在访问日志/浏览器历史中，安全加固见 issues/0008。

### 下游 API Key

- 下游 Key 存 SQLite api_keys 表（不再写配置文件）。格式 sk- 加 32 位随机十六进制（16 随机字节）。
- 首次启动：若存在遗留 settings.gateway_api_key 则迁移为默认 Key（全部模型），否则生成一个
  默认 Key 并只打印一次；后续启动复用已有 Key，不重复生成。
- Key 白名单为空表示允许网关暴露的全部模型；禁用 Key 鉴权失败；不允许的模型在触达供应商前
  返回 403；/v1/models 按 Key 白名单过滤。
- 通配绑定与回环绑定都必须鉴权；只有显式 server.allow_anonymous = true 才关闭下游鉴权
  （同时失去按 Key 的模型限制）。/healthz 始终免鉴权，裸 /llm_ping 也免鉴权。
- /admin/keys 允许创建/编辑/启停/删除 Key；Key 密文创建后不可修改；名称与白名单可改。
- 前端在服务端永不回显供应商上游 api_key 明文（只回掩码）。编辑供应商时提交空 api_key
  表示保留已存储值；表单未暴露的 headers/extra 字段为 nil 也表示不修改而非清空。
  编辑态“获取模型”干跑可用 provider id 复用已存上游密钥，仅本次请求使用且不落库。

## 影响

- 部署必须关注 LUCKY_JWT_SECRET：不设置会在重启后强制重新登录。
- 密码可通过环境变量固定；不要提交明文 compose 环境变量到公共仓库。
