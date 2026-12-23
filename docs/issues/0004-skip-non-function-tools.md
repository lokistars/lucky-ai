# 0004 Claude/Gemini 翻译静默跳过非 function 类型工具

- 严重度：中
- 来源：标记为 Excuse 的注释（已删除）
- 涉及：backend/internal/provider/claude.go（anthropicToolChoice 等）、backend/internal/provider/gemini.go（geminiToolChoice 等）

## 现状

当 OpenAI 请求的 tools/tool_choice 包含非 function 类型（例如新的内置工具类型）时，
翻译器直接 continue 跳过，不返回错误也不把该工具告知上游，请求可能以无工具或缺失工具的方式
继续执行。

## 问题

调用方以为工具可用，实际被代理静默丢弃，模型可能给出错误回答或无法完成任务，属于静默降级。

## 建议修复

- 对无法表达的工具类型返回 400（明确说明不支持的工具类型），或按厂商协议映射为等价能力。
- 在翻译前后保持工具数量一致性校验，并补充非 function 工具用例测试。
