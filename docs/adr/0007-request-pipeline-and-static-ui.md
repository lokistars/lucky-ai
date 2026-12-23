# 0007 请求管线、限流与静态 UI 托管

## 决定

### HTTP 路由与中间件

- 路由：数据面 /v1/chat/completions、/v1/models、/llm_ping；管理面 /admin/*；
  健康检查 /healthz；管理 UI 默认挂在 /ui/（server.web_base_url 可改）。
- 未知 API 路由返回 OpenAI 形状 JSON 404 而非 Go 文本 404，便于客户端判断地址错误。
- 中间件顺序：logging 最外层，其内 auth，再内 recover 与 handler；因此 401 与 panic 都会
  留下日志，且返回行记录客户端实际收到的状态。鉴权在日志之内确保被拒请求可见。
- /healthz 永远免 Key（探针无法带头，401 与未启动不可区分）；/llm_ping 裸探测免 Key，
  自定义 ?q= 或定向 ?provider= 在通配绑定上要求 Key；其余数据面均需启用 API Key 或显式
  allow_anonymous=true。回环监听不再豁免鉴权。
- /admin 除登录外均需管理 JWT；GET SSE 流因 EventSource 限制使用 cookie/查询参数中间件。
- 请求体上限 32MiB（防止多模态 base64 图撑爆堆）。客户端凭据支持 Authorization: Bearer
  与 x-api-key 两种头。
- 流式心跳间隔发送 SSE 注释，防中间反代 60s 读超时；逐次 flush 并禁用 nginx 缓冲；
  流中途失败发 OpenAI SSE error 事件后终止，不让客户端死等 [DONE]。
- 优雅关机：收到 SIGTERM/SIGINT 后先触发关机钩子唤醒长期 SSE 流，再停止接受新连接并等待
  in-flight 请求完成；超过 drain 窗口的流会被切断（有界停止优于挂死部署）；
  监听器由外部传入方便测试。ReadHeaderTimeout 防止建连不发头的 goroutine 泄漏。

### 滑动窗口限流

- 仅作用于 /v1/chat/completions；/v1/models、/llm_ping 等元数据接口不限流。
- 精确滑动窗口：记录每次准入时间戳（最旧在前），任意长度为 Window 的窗口内最多 Requests 次；
  越过窗口边界的突发不会被重复计数（区别于时钟对齐固定窗口）。
- 超限返回 429，带 Retry-After（到最老准入过期的秒数提示）与 OpenAI 错误体，且不触达上游；
  Requests=0 或省略即关闭限流（默认关闭，不悄悄限制生产流量）。

### 静态管理页托管

- findWebDist 在启动时定位前端构建产物：按运行工作目录检查 ./dist，然后兼容本地开发布局
  的 ../frontend/dist（backend/ 下运行）与 ./frontend/dist（仓库根运行）；找不到则仅提供 API。
- 有构建产物时管理 UI 仅在固定前缀下提供：裸前缀永久重定向到带斜杠形式以让相对资源正确解析；
  前缀内未知客户端路由 SPA 回退 index.html；前缀外非 API 路径返回 404，根路径不重定向到 UI；
  无构建产物时未知路由返回 API JSON 404。api 前缀永远不返回 HTML。
- web_base_url 由 config 规范化（见 ADR 0005）；handler 缓存 dist 路径，运行期不再反复探测文件系统。

## 影响

- /healthz 与裸 /llm_ping 是仅有的匿名数据/健康入口；其余均受 Key 或 JWT 保护。
- 静态 UI 路径与 API 前缀有冲突校验，避免部署时互相遮挡。
