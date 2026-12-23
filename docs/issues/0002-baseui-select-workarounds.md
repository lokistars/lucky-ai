# 0002 Base UI Select 使用未导出类型的 prop 与固定高度规避

- 严重度：中
- 来源：标记为 Excuse 的注释（已删除）
- 涉及：frontend/src/components/ui/select.tsx、frontend/src/components/model-select.tsx

## 现状

- 通过类型断言把 base-ui Positioner 运行时支持但 d.ts 未导出的 collisionAvoidance
  side: "none" / fallbackAxisSide: "none" 等属性传下去，强行禁止上下/左右翻转。
- Select 弹层使用固定高度（而非 --available-height CSS 变量）以规避
  ResizeObserver loop completed with undelivered notifications。
- ModelSelect 同样依赖未导出的运行时属性固定向下展开。

## 问题

依赖未类型化的内部运行时 prop 与固定高度，升级 base-ui 时容易静默失效；固定高度在小视口
可能截断选项，且与 issues/0001 的 console 屏蔽同源。

## 建议修复

- 跟踪 base-ui 版本，导出版本化的定位配置类型后移除 as 断言。
- 用经过 rAF 调度的动态高度替代固定高度，确认无 ResizeObserver 循环。
- 若必须保留固定策略，抽出带测试的适配层并锁定 base-ui 次版本。
