# lucky-ai

一个 OpenAI 兼容的 LLM 网关：下游应用一律用标准 OpenAI 格式调用，proxy 负责把请求
**转发/翻译**到各家大模型，并返回统一的标准 OpenAI 响应。

## 为什么需要它

私有大模型的入参/出参不一定符合 OpenAI 协议。proxy 把"协议差异"收敛到一个进程里，
对外只暴露一套 OpenAI API，下游应用无需感知每个厂商的差异。

## 架构

```
下游应用 (OpenAI SDK / dji-docchecker-agent)
        │  POST /v1/chat/completions   GET /v1/models
        ▼
   ┌──────────────────────────┐
   │  server (OpenAI 入/出)    │  统一 JSON / SSE 帧
   └──────────────────────────┘
        │  resolve by model
        ▼
   ┌──────────────────────────┐
   │  provider 适配器          │
   │  ├ Passthrough: 原样透传   │  OpenAI 兼容上游 (deepseek/qwen/vllm/...)
   │  └ Translator:  翻译      │  非 OpenAI 私有协议
   └──────────────────────────┘
```

### 两种适配器

- **Passthrough**（`openai-compat`）：上游本身说 OpenAI，proxy 只重写 URL 和鉴权头，
  字节级透传，零字段丢失，天然支持 SSE。
- **Translator**：上游不说 OpenAI，adapter 负责 `OpenAI 入参 -> 私有入参` 和
  `私有出参 -> OpenAI 出参`（含流式逐事件翻译）。

**非 OpenAI 协议的厂商由手写 Translator 翻译**：`claude`（Anthropic Messages API）和
`gemini`（generateContent API）都是自写 HTTP + 自写协议转换，不依赖任何厂商 SDK 或
统一框架——请求按厂商线格式重建，响应/SSE 逐事件翻译回 OpenAI，未支持的字段不会被
悄悄丢掉。

当前已注册的 `type`：

| type | 适配方式 | 厂商 |
|---|---|---|
| `openai-compat` | Passthrough | 一切 OpenAI 兼容上游：OpenAI、DeepSeek、Kimi、GLM、硅基流动、vLLM、Ollama `/v1`、OpenRouter、DashScope、火山方舟、百度千帆 `/v2`、one-api… |
| `claude` | Translator（手写 HTTP） | Anthropic Messages API |
| `gemini` | Translator（手写 HTTP） | Google Gemini generateContent API |
| `wencore` | Translator（手写 HTTP） | 民生 wen-core（appkey 鉴权 + `enable_thinking`） |
| `private-example` | — | 骨架，调用即报错，复制后改成自己的 type |
| `mock` | Translator（内置） | 模拟上游：立即返回固定回答，不接真实模型 |

## 目录

```
cmd/proxy/main.go              入口
internal/config/config.go      TOML 配置 + ${ENV} 展开
internal/provider/provider.go  Provider / Translator / Passthrough 接口 + 注册表
internal/provider/errors.go    UpstreamError：把上游 HTTP 状态码带到 server 层
internal/provider/openai_compat.go  OpenAI 兼容透传适配器
internal/provider/helpers.go        pickModel + extra 取值 + 共享 HTTP 客户端 / SSE 读取
internal/provider/claude.go         Anthropic Messages 手写翻译（无 SDK）
internal/provider/gemini.go         Gemini generateContent 手写翻译（无 SDK）
internal/provider/wencore.go        wen-core 私有网关（手写 HTTP 翻译）
internal/provider/private_example.go  非 OpenAI 适配器骨架（复制后填写）
internal/server/               OpenAI 兼容 HTTP 层（chat/completions + models + SSE）
    logging.go                 请求/响应日志中间件（结构化 slog，可按需记 body）
    admin.go                   供应商管理 API（/admin/providers，供前端管理页调用）
internal/store/store.go         SQLite 存储：供应商持久化（纯 Go 驱动，无 CGO）
```

## 快速开始

```bash
export DEEPSEEK_API_KEY=sk-...
go run ./cmd/proxy -config config.toml
```

首次启动会把 `config.toml` 里的 `[[providers]]` 导入 SQLite（`storage.path`，默认
`data/proxy.db`），并在 `api_keys` 表为空时生成一个名为 default、允许全部模型的
下游 API Key（完整 key 打在启动日志里，之后可在管理台「Keys」页查看/复制/修改）。
之后**以数据库为准**，供应商、别名与 Keys 在管理页增删改即时生效，无需重启或改
配置文件。删除数据库文件即可回到"从配置文件重新导入"的初始状态。

配置里引用了未设置的 `${VAR}` 会直接启动失败。

下游调用（标准 OpenAI 格式）：

```bash
curl http://localhost:8080/v1/chat/completions \
  -H "Authorization: Bearer your-shared-key" \
  -H "Content-Type: application/json" \
  -d '{"model":"deepseek-chat","messages":[{"role":"user","content":"hi"}]}'
```

流式加 `"stream":true` 即可。

## 接入一个新的私有模型

1. 复制 `internal/provider/private_example.go` 成新文件，改 `Register("...")` 的名字。
2. 实现 `Chat`（`translateReq` / `translateResp`）和 `ChatStream`（`translateStreamEvent`）。
3. 在管理页（或 `config.toml` 首次种子）添加供应商，`type` 填注册名。

若私有模型恰好是 Claude / Gemini 这类非 OpenAI 协议，直接复制
`internal/provider/claude.go` 或 `gemini.go` 成新文件、改 `Register("...")` 名和
请求/响应转换函数即可；说 OpenAI 协议的模型一律用 `openai-compat` 透传，无需写代码。

## 运行时行为

- **供应商动态管理**：供应商存 SQLite，管理页 / 后台 API
  （`GET/POST /admin/providers`、`PUT/DELETE /admin/providers/{id}`、
  `GET /admin/provider-types`）在线增删改；每次保存先按启动标准校验（未知 type、
  重复名称、重复模型、缺模型都会拒绝），再原子地热切换内存中的适配器列表，失败则
  保留旧列表并返回原因。上游 api_key 写入后不再回显（列表里只有 `has_api_key`）；
  `POST /admin/providers/fetch-models` 用提交的连接信息直连上游列模型（不落库），
  供管理页“获取模型”按钮自动回填模型列表，支持 openai-compat / claude / gemini。
  编辑时留空 api_key 表示保持不变。管理台（/ui/）需登录后才能访问：账号固定为
  `lucky`，密码可由 `LUCKY_ADMIN_PASSWORD`（兼容 `ADMIN_PASSWORD`）指定，未设置时每次
  启动随机生成 8 位字母+数字并打印在启动日志；除 `POST /admin/auth/login` 外的
  `/admin/*` 与并发 SSE 均要求登录返回的 JWT（72 小时 / 3 天有效，支持注销吊销）。SSE 因
  EventSource 无法设置请求头，额外接受登录时下发的 HttpOnly Cookie（或查询参数 token）。
  `/v1/*` 数据接口仍需要下游 API Key。

- **用量统计**：每个模型请求完成后由中间件出口统一落 `usage_events` 表（翻译路径复用
  上游 usage，openai-compat 透传非流式嗅探 + 流式注入 `stream_options.include_usage` 后
  剥除，均不改变业务字节）；`GET /admin/usage/summary` 返回聚合（总量/失败/平均延迟/
  按供应商/按天），`GET /admin/usage/events` 返回分页明细（limit/offset/按供应商过滤）。
  两个接口都接受 `?from=&to=`（unix 毫秒，左闭右开，上限 366 天）或 `?days=1|7|30`，
  并支持 `?provider= / ?model= / ?host= / ?key_id=` 过滤；每条明细记录发起请求的
  `key_id` 与 `key_name` 快照。
  数据默认保留 90 天（`usage.retention_days`，也可在管理台右下角「设置」中修改并持久化到 SQLite，保存后立即按新窗口清理一次）：启动时与每 24 小时自动清理过期行。

- **模型计价**：价格按 `(provider, model)` 维护，存 SQLite `model_prices` 表，由管理台
  「模型」页或 `GET /admin/model-prices`、`PUT /admin/model-prices` 维护。填写的是每 token
  美元单价（如 `0.000002`，等于 `$2.00 / 1M tokens`），支持输入、输出、缓存读取、缓存写入
  四项，留空表示免费，四项都留空保存即清除该模型价格；不内置任何厂商默认价格。
  写入用量时按当时价格计算并快照到 `usage_events` 的 `input_cost_nano / output_cost_nano /
  cache_read_cost_nano / cache_write_cost_nano / total_cost_nano`（纳美元整数，1e-9 USD），
  同时记录 `cache_read_tokens / cache_write_tokens` 与是否已定价（`priced`）；后续改价只影响
  新请求，不重算历史。用量汇总与明细接口返回这些费用字段。

- **严格路由**：`model` 必须精确出现在某个 `[[providers]]` 的 `models` 里，否则返回
  `404 model_not_found`，不会把未知模型转发给「第一个 provider」。启动时还会拒绝
  「provider 没有任何模型」和「同一模型被两个 provider 声明」的配置。
- **鉴权（Keys）**：下游 API Key 全部存 SQLite `api_keys` 表，通过管理台「Keys」页或
  `GET/POST /admin/keys`、`PUT/DELETE /admin/keys/{id}` 维护，配置文件不再有 `api_key`。
  每个 Key 自动生成为 `sk-` 前缀 + 32 位十六进制随机字符，可启停，并可配置可用模型白名单
  （网关对外模型名，空列表表示全部模型）。`/v1/*` 请求必须携带 `Authorization: Bearer <key>`
  或 `x-api-key: <key>`，否则返回 401；`GET /v1/models` 只返回该 Key 允许的模型；
  `POST /v1/chat/completions` 请求未授权模型返回 `403 model_not_allowed`。
  首次启动若 `api_keys` 为空会自动生成名为 default、允许全部模型的 Key 并打进启动日志
  （老库的 `settings.gateway_api_key` 会自动迁移为默认 Key）；`server.allow_anonymous = true`
  可显式关闭鉴权，但此时按 Key 的模型限制也不生效。回环监听不再免鉴权。
  配置里引用的 `${VAR}` 未设置时加载即报错，不会展开成空串。
  `GET /healthz` 和裸 `GET /llm_ping`（不带任何参数）不需要 key——探针没法带 key，而
  返回 401 的探针和根本没起来的 Pod 在编排系统眼里是一回事。`/llm_ping?q=...` 可传
  任意 prompt 调上游模型，`/llm_ping?provider=<name>` 探测指定供应商（用其第一个模型），
  `/llm_ping?provider=all` 并发探测全部启用供应商并逐项返回结果；带参数都视为定向调用，
  必须携带有效 Key，且 `?model=` 同样受该 Key 的模型白名单约束。注意 `/llm_ping` 会真实
  调用上游模型（消耗 token），暴露到不可信网络时请自行用网络策略限制来源。
- **上游鉴权头**：`[[providers]]` 的 `auth_header` 可以改写 `api_key` 放在
  哪个请求头。不写时各适配器保持原生鉴权（`openai-compat` 是
  `Authorization: Bearer <api_key>`，`wencore` 是 `appkey: <api_key>`，`claude` 是
  `x-api-key: <api_key>`，`gemini` 是 `x-goog-api-key: <api_key>`）；写了
  `auth_header` 则把 `api_key` **原样**放进该头，前缀
  自己拼进 `api_key` 里即可，例如 `api_key = "Token sk-..."`、
  `auth_header = "X-Api-Key"`。所有适配器都生效；原生鉴权头会被替换掉，不会出现两个凭据。
- **自定义请求头**：`headers = { "X-Tenant" = "team-a", "X-Api-Version" = "2024-10-21" }`
  会附加到发往该上游的每个请求上（支持 `${ENV}` 展开），所有适配器生效；与鉴权头同名时以鉴权头为准。
- **优雅关闭**：SIGTERM / SIGINT 后停止接新连接，等待进行中的请求跑完，最长
  `server.shutdown_timeout`（默认 30 秒）。超过窗口仍在进行的流式回答会被切断——有界的
  停止好过让发布永远卡住。这个值要小于编排系统的 kill 宽限期。
- **上游重试**：429 / 500 / 502 / 503 / 504 和传输层错误重试一次（`upstream.retries`
  可调，`0` 关闭），退避从 `upstream.retry_backoff` 开始翻倍。400 / 401 / 404 这类
  确定性错误不重试——同样的请求第二次一定同样失败，只会让下游多等一轮。
  **流式不重试**：一旦有一个 chunk 已经发给下游就无法重来。重试次数记在响应行的
  `retries` 字段上，否则一个不稳的上游在日志里是隐形的。
- **上游错误码透传**：上游的 401/429/400 原样返回给下游，未识别的失败归为 502，
  不再一律压成 500。
- **参数存在性**：`temperature: 0` / `top_p: 0` 这类合法零值会真正传给上游，
  不会被当成「未传」而回退到上游默认值。
- **流式**：SSE 带 `X-Accel-Buffering: no`，空闲每 15s 发一次 `: ping` 注释帧，
  出错时发 OpenAI 形状的 error 事件并补 `data: [DONE]`。
- **限额**：请求体内存上限 32 MiB（超出 413）；非流式上游调用默认 5 分钟超时
  （`upstream.timeout` 可改），流式由下游连接生命周期决定。

### 日志

结构化日志走 `log/slog`，每个请求两行，用 `trace_id` 关联：

```
level=INFO event=request session_id=sess-42 trace_id=4bf92f3577b34da6a3ce929d0e0e4736
        method=POST path=/v1/chat/completions remote=127.0.0.1:64149 ua=curl/8.19.0 content_length=66
level=INFO event=response session_id=sess-42 trace_id=4bf92f3577b34da6a3ce929d0e0e4736
        status=200 dur_ms=904 resp_bytes=194 model=fake-model stream=true provider=fake route=passthrough ttfb_ms=2
        messages=2 tools=1 temperature=0 max_tokens=256 finish=stop
```

- **会话/追踪 id**：会话 id 从 `X-Session-Id` 取（没带不记）；追踪 id 从 `X-Trace-Id`
  头取，原样作为日志关联键 `trace_id`，没带 `X-Trace-Id` 时 proxy 自动生成一个，保证
  请求/响应两行始终可关联。出问题时通常是拿响应行的 `status` 筛选，不该再让运维做一次
  跨行关联。
- **来源地址**：请求行 `remote` 优先取请求的 `Host` 头（裁剪至 128 字符），为空时
  回退到 TCP 源地址 `r.RemoteAddr`。
- **请求参数**：`messages` / `tools` / `stop` 是数量，`temperature` / `top_p` /
  `max_tokens` / `response_format` 只在客户端真的传了才输出。刻意区分「传了 0」和
  「没传」——`temperature=0` 是确定性解码，没传则是走上游默认值，两者行为不同。
  提示词内容和工具 schema 不算参数，日志也不记录请求/响应原文（无开关）。
- **响应参数**：`finish`（结束原因）、`resp_bytes`。回答正文不记。
- `provider` / `route` 是 proxy 独占的信息：命中了哪个 `[[providers]]`、走的是
  `passthrough`（原样透传）还是 `translate`（手写 Translator 翻译）。
- `ttfb_ms` 是首个上游字节到达的时间。流式回答动辄几十秒，总耗时说明不了用户等了多久。
- **不记录 token 用量**：日志只记请求/响应元数据（状态、耗时、模型、供应商等），
  `prompt_tokens` / `completion_tokens` / `total_tokens` 只写入 SQLite 的
  `usage_events` 表供「用量」页统计，不输出到日志。
- 4xx 记 `WARN`，5xx 记 `ERROR`；`/healthz` 探活成功时不写日志。

**落盘与滚动**：`log.dir` 留空写 stdout；设置后写入 `<log.dir>/proxy.log`，单份达到
`log.max_size_mb`（默认 50 MB）即滚动，超过 `log.max_age_days`（默认 7 天）的旧文件
自动删除。滚动文件形如 `proxy-2026-11-05T11-33-04.123.log`。

启动时会先探测 `log.dir` 能否创建和写入——库是懒打开的，而 slog 会静默丢弃写失败，
不探测的话配错目录看起来就和「网关没人用」一模一样。

## 契约

OpenAI 结构体统一用 `github.com/sashabaranov/go-openai` 作为"唯一真值"：它是 server
层与所有 Translator 之间共享的协议类型，手写翻译（claude / gemini / wencore）都在
OpenAI 类型与厂商线格式之间转换。
