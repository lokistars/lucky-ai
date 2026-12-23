# 0006 用反射读取上游错误 StatusCode 字段

- 严重度：低
- 来源：标记为 Excuse 的注释（已删除）
- 涉及：backend/internal/provider/errors.go（statusField、statusFromError）

## 现状

WrapUpstream/statusFromError 沿错误链遍历，除了接口/类型判断外，还用反射读取任意错误的
导出整型字段 StatusCode，以兼容“手写或内置上游客户端”把 HTTP 状态暴露为字段的情况。

## 问题

反射按字段名约定探测错误对象，脆弱且掩盖了缺少显式错误契约的问题；新错误类型若不满足字段
约定会被错误归类为 502。

## 建议修复

- 定义显式接口（例如 HTTPStatus() int 或 StatusCode() int）并让各适配器错误实现它。
- 移除反射路径；仅在确有第三方错误无法改造时保留最小适配并用类型注册表替代任意反射。
