# 0001 前端用 console.error 屏蔽 ResizeObserver 循环警告

- 严重度：中
- 来源：标记为 Excuse 的注释（已删除）
- 涉及：frontend/src/main.tsx

## 现状

main.tsx 在应用启动时 monkey-patch console.error，过滤包含
"ResizeObserver loop completed with undelivered notifications" 的错误，以掩盖 Base UI
浮层组件测量尺寸触发的浏览器警告。

## 问题

屏蔽全局 console.error 会连带吞掉其它包含相同文案或开发期真正需要的报错；根因（浮层尺寸在
ResizeObserver 回调内同帧变化）没有解决，只是把症状藏起来。

## 建议修复

1. 排查各浮层（Select、ModelSelect、Dialog）在 ResizeObserver 回调内改变尺寸的路径，
   必要时用 requestAnimationFrame 延迟测量或应用固定的定位/高度约束。
2. 修复后删除 console.error 补丁，恢复浏览器原生报错。
3. 升级 Base UI 后回归验证警告不再出现。
