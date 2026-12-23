# 0005 panic 恢复在已写响应后追加错误体会破坏响应

- 严重度：低
- 来源：标记为 Excuse 的注释（已删除）
- 涉及：backend/internal/server/middleware.go（recoverMiddleware）

## 现状

recoverMiddleware 捕获 panic 后无条件写 OpenAI 500 JSON。如果流式处理已经写出 200 与部分
响应体，WriteHeader 会被 net/http 忽略，错误 JSON 被追加到已发送的流或响应体末尾，依赖注释
说明“总比没有强”。

## 问题

向已提交的响应追加 JSON 错误会污染 SSE 流（客户端解析到坏帧）或破坏非流式响应格式；
若为流式请求，应通过 SSE error 事件终止而不是拼接普通 JSON。

## 建议修复

- 记录是否已写响应状态/是否流式；已提交时只记录日志并按流协议发送错误事件（能写则写），
  不再追加裸 JSON。
- 未提交时正常返回 500 JSON。补充已写部分响应后 panic 的测试。
