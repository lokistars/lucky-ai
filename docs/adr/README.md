# 架构决策记录（ADR）

本目录保存 lucky-ai 仓库中原本散落在代码注释里的重要、非显然设计决定。
2026-12 的注释清理把所有实现注释移出源码，可执行的决策集中在这里；
待修复的取巧实现记录在 ../issues/。

| 编号 | 标题 |
| --- | --- |
| [0001](0001-gateway-architecture-and-providers.md) | 网关架构、供应商适配与别名路由 |
| [0002](0002-admin-auth-and-api-keys.md) | 管理台鉴权与下游 API Key |
| [0003](0003-usage-accounting-and-pricing.md) | 用量记账、定价与保留策略 |
| [0004](0004-logging-and-observability.md) | 日志、关联 ID 与可观测性 |
| [0005](0005-sqlite-store-and-config.md) | SQLite 存储与配置加载 |
| [0006](0006-passthrough-translation-retry.md) | 透传、协议翻译与重试 |
| [0007](0007-request-pipeline-and-static-ui.md) | 请求管线、限流与静态 UI 托管 |
| [0008](0008-frontend-console.md) | 前端管理台 |
| [0009](0009-comment-policy-and-ratchet-lint.md) | 注释禁令与 ratchet lint |

约定：本仓库 Go 与 TypeScript 源码不再保留实现注释；功能性指令注释
（如 go:build、go:generate、nolint、eslint-disable、@ts-expect-error、三斜线指令）除外。
新决定请写成新的 ADR，或更新对应 ADR。