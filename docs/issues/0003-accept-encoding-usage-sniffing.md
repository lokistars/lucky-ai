# 0003 透传丢弃 Accept-Encoding 以保证 usage 嗅探可读

- 严重度：高
- 来源：标记为 Excuse 的注释（已删除）
- 涉及：backend/internal/server/passthrough.go

## 现状

透传转发时主动删除客户端的 Accept-Encoding 头，让 Go http.Transport 自行协商 gzip 并透明
解压，从而让非流式响应体 tee 出来的 usage 嗅探与流式 SSE 行解析能读到明文 JSON。若透传
客户端自己的 gzip，扫描二进制会静默记录 0 token。

## 问题

改变了下游客户端与上游之间的内容协商行为，可能让原本期望 br/zstd 或 gzip 显式返回的上游
行为不同；而且一旦 future 上游返回非 gzip（或 transport 未自动解压的情况），用量记账仍会
静默丢失。这是用代理层的全局副作用换取记账正确性。

## 建议修复

- 嗅探副本按响应的 Content-Encoding 自行解压（gzip/br/zstd）后再解析 usage，原响应字节
  继续原样转发给客户端，不修改 Accept-Encoding。
- 增加带 Content-Encoding: gzip 的端到端测试，断言客户端收到压缩字节且 usage 正确入账。
- 无法解压时记录显式日志/指标而不是 0 token。
