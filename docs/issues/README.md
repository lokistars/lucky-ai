# 待修复技术债

这些 issue 来自 2026-12 注释审计中标记为 Excuse 的注释：代码用解释性注释合理化了取巧实现。
对应注释已删除，决定与背景见 ../adr/。若已创建 GitHub issue，可在表格中补充链接。

| 编号 | 严重度 | 标题 | GitHub Issue |
| --- | --- | --- | --- |
| 0001 | 中 | 前端用 console.error 屏蔽 ResizeObserver 循环警告 | [#1](https://github.com/lokistars/lucky-ai/issues/1) |
| 0002 | 中 | Base UI Select 使用未导出类型的 prop 与固定高度规避 | [#2](https://github.com/lokistars/lucky-ai/issues/2) |
| 0003 | 高 | 透传丢弃 Accept-Encoding 以保证 usage 嗅探可读 | [#3](https://github.com/lokistars/lucky-ai/issues/3) |
| 0004 | 中 | Claude/Gemini 翻译静默跳过非 function 类型工具 | [#4](https://github.com/lokistars/lucky-ai/issues/4) |
| 0005 | 低 | panic 恢复在已写响应后追加错误体会破坏响应 | [#5](https://github.com/lokistars/lucky-ai/issues/5) |
| 0006 | 低 | 用反射读取上游错误 StatusCode 字段 | [#6](https://github.com/lokistars/lucky-ai/issues/6) |
| 0007 | 低 | 前端并发 SSE 静默忽略坏帧 | [#7](https://github.com/lokistars/lucky-ai/issues/7) |
| 0008 | 中 | SSE 鉴权接受查询参数 JWT | [#8](https://github.com/lokistars/lucky-ai/issues/8) |
