# 0009 注释禁令与 ratchet lint

## 背景

2026-12 对仓库 Go 与 TypeScript 源码做了全量注释审计：原有 936 个注释块
（Go 756、TypeScript 180）被分为 Tautology（复述代码）、Excuse（为取巧实现开脱）、
Stale（与现状不符）、Decision Record（重要且非显然的设计决定）四类。
Tautology、Stale、Excuse 直接删除（Excuse 另建 issue，见 ../issues/），
Decision Record 汇总迁入本目录 0001–0008。

## 决定

- 源码中禁止实现注释，避免注释随代码腐化或成为取巧实现的遮羞布；设计理由只写在 ADR 中，
  代码符号应自解释。
- 功能性指令注释豁免：Go 的 go:build、go:generate、nolint、lint:、line、export、extern、
  cgo/#cgo 与 “Code generated” 标记；TypeScript 的 eslint-disable/enable、
  @ts-expect-error/ignore/nocheck、prettier-ignore、vite-ignore、biome-ignore、
  三斜线引用、@__PURE__、istanbul/c8 ignore 等。
- Go 规则由 backend/internal/commentlint/commentlint_test.go 实现，随 go test ./... 执行；
  TypeScript 规则由 frontend/scripts/comment-lint.ts 实现，入口为 bun run lint:comments。
- 两条规则共用仓库根目录的 .commentlint-baseline.json，按语言记录各文件允许的注释块上限。
  ratchet 策略：实际数量超过 baseline 即失败；只允许把 baseline 调低，不允许未经审查抬高。
  当前清理后 baseline 为空（即全面禁止），后续若因清理未完成暂时保留注释，按文件登记数量
  并逐步下调；--update（TS）与 COMMENTLINT_UPDATE=1 go test（Go）用于重写 baseline。

## 影响

- 新增注释会在测试/检查阶段被拦下；需要解释设计时写 ADR 并引用编号。
- 当前已有 8 个待修复技术债记录在 docs/issues/0001–0008.md。
