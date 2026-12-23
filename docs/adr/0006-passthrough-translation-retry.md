# 0006 透传、协议翻译与重试

## 决定

### 透传（openai-compat）

- 共享 HTTP client 不设 client-level Timeout，否则会切断长流式响应；以 ResponseHeaderTimeout
  约束无响应上游，请求 context 在客户端断开时取消；非流式请求另受 upstream.timeout 约束。
- 路径拼接用 joinURLPath 把入站 /v1 前缀替换为上游 base_url 对应根，避免 /v1/v1 双前缀。
- 请求体按尝试重放：每次重试从缓存副本重建 body；流式上游仅在未设置 stream_options 时注入
  stream_options.include_usage，以便最终 SSE chunk 带 usage；已设置则不动。
- SSE 流式转发逐行读取：把 data chunk 里的 usage 对象取出记账并从下发给客户端的字节中剥离；
  usage:null 按无用量忽略；无法解析或无 usage 的行原样透传不丢弃；SSE 行扫描缓冲大于默认
  64KiB，防止推理模型超长单行截断；首条 SSE 行到达即记录 ttfb。
- 非流式响应旁路 tee 一份副本解析 usage/finish，原字节不变转发；无 usage 字段不记录。
- 转发时剔除 hop-by-hop 头与客户端鉴权头（不透传代理自己的 Key），再注入上游鉴权与自定义头。
- 主动丢弃客户端 Accept-Encoding：Go transport 只有在自行协商编码时才透明解压；若透传客户端
  gzip，响应可能压缩导致 usage 嗅探读到二进制记 0 token。代价是依赖 transport 自动协商，
  已登记为待改进项 issues/0003。
- 上游调用发出前增加并发计数，响应体完全消费（流排空/非流读完）后才减少；提前关闭前小量
  drain 使连接回池。
- 上游错误：UpstreamError 携带上游 HTTP 状态，WrapUpstream 从错误链提取（含反射读取
  导出 StatusCode 字段，见 issues/0006）；无法判定时按 502；回传下游时保留 401/429/400
  等状态码以便 SDK 分支重试。错误体为 OpenAI 的 error 对象。

### 重试策略

- 仅瞬时失败可重试：429、500、502、503、504 与传输错误；确定性 400/401/404/422 不重试。
  Translator 错误只有携带上游状态才可重试（代理自身生成的参数错误每次必然失败）。
- 重试次数是额外尝试数，退避首次等待后逐次翻倍；重试预算共享同一个 context 超时：
  非流式请求的总等待不超过 upstream.timeout，重试不能延长承诺时间。
- 重试同时计入并发计数（每个真实上游调用一单位）。

### Translator 通用

- auth_header 未设置时保持各适配器原生鉴权；设置后 api_key 原样放入该头（scheme 前缀属于
  api_key 本身）。extra 自定义头在所有调用中携带；与鉴权头同名时专用设置胜出。
- 每个适配器单独实现 ListModels 时走 {base}/models 或对应协议路径，结果去重排序。
- 流式响应由 server 包装为 OpenAI SSE 帧；客户端断开时排空 channel。

### Claude（Anthropic Messages）

- 原生 x-api-key；base_url 容忍已带 /v1。Anthropic 必须带 max_tokens：客户端未传
  max_tokens/max_completion_tokens 时使用配置默认值。
- system/developer 消息合并为顶层 system 字符串；tool_result 以 user 消息内 tool_result 块
  承载；assistant 工具调用映射 tool_use 块；tool_choice 映射 auto/any/none/named；
  非 function 类型工具不支持（当前跳过，见 issues/0004）。
- 响应 stop_reason 映射 OpenAI finish_reason；usage 区分未缓存输入、cache read、cache write；
  流式事件翻译为 OpenAI chunk。

### Gemini（generateContent）

- 原生 x-goog-api-key；base_url 容忍已带 /v1beta，路径为 /v1beta/models/{model}:generateContent
  或 :streamGenerateContent；模型名来自请求。
- 支持 systemInstruction、文本与图片（data URL → inlineData，http(s) → fileData）、
  functionCall/functionResponse；函数参数 JSON Schema 原样传递，不重新建模以免丢关键词；
  tool result 非 JSON 时包成 {"result": ...}；tool_choice 映射 AUTO/ANY/NONE/named；
  非 function 工具跳过（issues/0004）。
- finishReason 映射 OpenAI；usageMetadata 映射 OpenAI usage；thinking part 映射为
  reasoning_content；SSE 只处理 data 行，跳过未知事件形状，不因单个坏事件失败；
  流级 error 对象按错误处理。

### wen-core

- 上游“类 OpenAI”但有三处差异，故不能透传：appkey 裸头鉴权、请求需
  chat_template_kwargs.enable_thinking、响应可能用 messages（复数）并带 reasoning_content。
- 上游固定单模型 Ywen-core：上游模型名固定为 default_model，否则首个声明模型，再否则硬默认，
  不透传下游模型名。endpoint 容忍 base 已带 /chat/completions。
- 请求序列化后再经 map 重排并恢复 Request.Present 中客户端显式发送的零值标量
  （temperature=0、top_p=0 等被 go-openai omitempty 丢弃）；流式扫描缓冲同样加大。

### 延迟模拟与内建适配器

- latency 的 delay 与 delay_min/delay_max 互斥且范围需有序；仅作用于非流式 Chat，
  流式不延迟；等待受 context 取消中断（客户端离开/超时优先）。
- mock 立即返回固定 completion，延迟由统一的 latency 包装提供，不内置在 mock。
- 私有协议骨架 private_example 拒绝构造，避免假成功；复制后实现 translate 函数。

## 影响

- 透传保持字节级兼容，但 usage 嗅探依赖未压缩响应（见 issues/0003）。
- 任意 OpenAI 参数在目标协议可表达范围内尽量直通，不做厂商 SDK 转换。
