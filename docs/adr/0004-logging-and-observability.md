# 0004 日志、关联 ID 与可观测性

## 决定

### 日志输出与格式

- 使用 slog，level 为 debug/info/warn/error，format 为 text（默认）或 json。
- slog 默认 msg 键重命名为 event，每行以 event=request / event=response 开头。
- log.dir 为空写 stdout（容器推荐）；非空使用 lumberjack 滚动文件。启动时显式探测目录与文件
  可写，因为 lumberjack 懒打开且 slog 静默丢弃写错误，坏路径否则看起来像安静网关。
- 轮转默认 50MB / 保留 7 天；MaxBackups 留 0，只按年龄保留；备份文件名用本地时间，
  与日志行内时间同钟。

### 请求日志

- 中间件在请求到达与返回各写一行；返回行补充 status、latency、provider、route、model、
  stream、ttfb、retries、生成参数、下游 Key、上游模型等 handler 内才得知的信息。
- 日志永不记录 prompt/response 内容与 token 用量；内容属于调用方，用量属于 usage_events。
- 生成参数只记录客户端显式发送的顶层字段（依据 Request.Present），因此显式 temperature=0
  会被记录，而未发送不会记成 0；max_completion_tokens 优先于旧字段 max_tokens。
- 健康探针仅失败时记录，避免按轮询频率刷屏；认证在日志中间件之内，因此 401 也会留痕。
- 日志中间件位于 recover 之外层：panic 被 recover 转为 500 后，返回行仍能记录客户端实际收到的
  500 而非 panic 前的 200。4xx 用 WARN、5xx 用 ERROR，使失败在常见线上级别可见。
- 中间件未安装（单测直接调用 handler）时所有记录 helper 为 no-op，handler 无需判空。

### 关联 ID

- 固定使用 X-Session-Id 与 X-Trace-Id，不提供配置：组织内已统一，避免运维记第二套头名。
- X-Request-Id 不被读取。trace_id 取 X-Trace-Id，否则生成 16 位十六进制随机值；
  header 值裁剪并限制最大 128 字符，防止客户端放大每行日志。同一值同时写入请求行、
  返回行与 usage_events.trace_id；返回行重复 session/trace，便于按状态/延迟过滤时直接定位会话。

### 其他可观测量

- 上游 host 由 provider baseURL 异步解析为 IP（显式 IP 直接使用，不阻塞请求路径）；
  退出钩子尽力读取结果写入日志。
- ttfb 只记第一次上游字节到达（流式为第一个 token，即用户感知延迟）；非流式为响应头到达。
- retry 计数写入返回行，否则“第二次才成功”的抖动上游不可见。
- 流式 usage 可能多次上报（含全零快照）：全零快照不得覆盖此前真实用量；cache 计数按字段
  正数合并；OpenAI cached_tokens 与 DeepSeek prompt_cache_hit_tokens 都映射为 cache read。
- 并发度快照纯内存保存，按供应商统计实时在途上游 HTTP 调用数（重试每次计一单位），
  归零的供应商仍保留显示 0；订阅通道容量 1，慢消费者只看到最新快照不积压；
  通过 SSE 推送，支持关机钩子立即结束流，避免 Shutdown 等满 drain 窗口。
- statusWriter 必须透传 http.Flusher 与 Unwrap；否则 SSE 的类型断言失败，流会被缓冲到结束。
- 流式响应发送 SSE 注释心跳防 nginx 默认 60s 读超时断开长思考；响应头禁 nginx 缓冲并逐次 flush；
  客户端中途断开时继续排空 provider channel 防止 goroutine 永久阻塞。

## 影响

- 失败原因当前只存在结构化日志中，usage_events 表无 error 列。
- trace_id 贯穿请求/响应日志和用量记录；但 panic 日志与进程级日志不含 trace_id。
