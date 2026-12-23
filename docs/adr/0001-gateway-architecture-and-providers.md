# 0001 网关架构、供应商适配与别名路由

## 背景

lucky-ai 是一个 OpenAI 兼容 LLM 网关：下游应用只说标准 OpenAI 协议，
上游可能说 OpenAI、Anthropic Messages、Gemini generateContent，或类似 wen-core 的变体。

## 决定

### 适配器两类

- **Passthrough**：上游已说 OpenAI 协议（deepseek、qwen、vllm、openrouter 等）。
  server 做字节级反向代理，只重写 URL 与鉴权头，不做 JSON 重编码。
- **Translator**：上游不是 OpenAI 协议（claude、gemini、wencore、mock 等）。
  适配器把 OpenAI 请求映射为上游格式，再把上游响应（含流式 SSE）归一化回 OpenAI 形状；
  JSON/SSE 分帧由 server 负责，适配器只做字段翻译，避免引入厂商 SDK 导致参数被静默丢弃。

适配器通过 init() 调 provider.Register 注册到 registry；admin UI 的类型下拉来自
RegisteredTypes（排序后）。provider.New 构建适配器时统一套上 latency 模拟，
但 passthrough 不经过 New 的 Chat/ChatStream 路径，无法延迟，配置了延迟会直接报错。

### 适配器契约细节

- Request.Present 记录客户端显式发送的顶层 JSON 字段。go-openai 的值类型字段分不清
  “显式传 0”（例如 temperature=0 贪心解码）与“未传”，所以 presence 只能来自原始 JSON。
- 未安装 cache usage reporter 时 ReportCacheUsage 为 no-op。
- StreamEvent 要么是 chunk 要么是终止 error；provider 至多发一个 error 后关闭 channel。
- ModelLister 可选，admin API 用它让 UI 自动填充模型列表。
- 手写 translator 以 default_model 优先、否则第一个声明模型作为下游未指定模型时的回退；
  构建时既无 models 又无 default_model 视为配置错误。
- private_example 是供复制的骨架，构造时故意返回错误，避免误注册后返回占位回复。

### 供应商生命周期与校验

- 供应商定义存 SQLite：首次启动（providers 表为空）把 config.toml 的 [[providers]]
  作为种子导入，此后数据库为唯一事实来源，配置文件中的列表不再覆盖。
- 每次 admin 变更先对“变更后的完整供应商集合”做与启动相同的校验（适配器可构造、
  启用供应商必须有模型、启用供应商之间不能重复声明同一模型），通过后热重载运行时
  适配器列表；失败则保持旧列表不变并返回原因，数据库与运行态不会静默分叉。
- enabled 用指针区分“省略=启用”与显式 false；禁用供应商跳过构造与重复模型检查，
  其无效配置不阻止启动。空供应商集合合法（全部禁用时请求返回无供应商服务该模型）。
- 启动校验拒绝：没有模型的启用供应商、两个启用供应商声明同一模型（否则路由取决于顺序）。

### 模型解析、别名与 /v1/models

- 路由严格匹配：未知模型返回 404，绝不转发给第一个供应商。
- 别名映射 下游模型名 → (provider, model)。真实供应商模型名优先于同名别名。
- 仅启用的别名生效；目标供应商被删除或模型不存在时别名保持存储但不可解析（resolved=false），
  请求按普通未知名处理返回 model_not_found，不会路由到陌生目标；禁用供应商可作为目标，
  重新启用后别名恢复可用。
- 别名名字符集排除 JSON 特殊字符，使其可无转义地替换进透传请求体的 model 字段。
- 别名解析改变模型名时，透传只重写顶层 model 字符串的字节，其余字节（字段顺序、空白、
  未知字段）保持不变；若值相同直接返回原切片，零别名热路径零分配。用量明细同时记录
  请求模型名与真实上游模型名。
- GET /v1/models 以真实模型优先，合入目标和启用状态都有效的别名（owned_by 为目标供应商），
  排序去重；禁用或失效的别名隐藏；最终按 API Key 白名单过滤。
- GET /llm_ping：无参数探测第一个供应商的默认模型或首个声明模型；?provider= 定点探测该供应商
  并用其 default_model 优先；?model= 走与业务一致的 resolve（支持别名）；未知为 404；
  provider 未声明模型按失败返回且不发上游请求。裸探测对通配绑定也免 Key，但自定义 ?q=
  或定向 ?provider= 在通配绑定上需要 Key，回环地址不再有任何鉴权豁免。

## 影响

- 增加新协议 = 实现 Translator 接口并注册，不需要改 server。
- 别名与模型校验保证路由确定性；数据库是运维配置的唯一写入口。
