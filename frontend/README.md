# lucky-ai 前端

React 19 + TypeScript + Tailwind 单页应用：网关管理台。供应商增删改（保存即热生效，
后端持久化到 SQLite）、模型列表、连通性探测。生产构建产物 `dist/` 由 Go 后端直接
挂载服务（见 `backend/internal/server/static.go`）。

## 技术栈

- **运行时 / 构建 / 依赖管理**：Bun（无 Vite、无 Node）
  - `bun install` 依赖管理（`bun.lock` 锁定版本；镜像内用 `oven/bun` 构建）
  - `bun --hot serve.ts` 开发服务器（`Bun.serve` + HTML imports + HMR，`/v1`、`/admin`
    等网关接口代理到 Go 后端）
  - `bun build.ts` 生产构建（`Bun.build`，产物输出 `dist/`）
- **样式**：Tailwind CSS v4（`bun-plugin-tailwind` 插件）+ shadcn 风格变量
  （`src/styles/globals.css`），支持亮/暗色主题
- **组件**：@base-ui/react（headless 原语）+ `class-variance-authority`/`clsx`/`tailwind-merge`
  封装在 `src/components/ui/`（button / input / select / dialog / switch / badge / card /
  confirm-dialog）
- **图标**：lucide-react

## 开发

```bash
bun install          # 生成/更新 bun.lock 与 node_modules
bun run dev          # 开发服务器 http://127.0.0.1:8887（含 HMR 与后端代理）
```

`/v1/*`、`/admin/*`、`/llm_ping`、`/healthz` 在开发时代理到 Go 后端，默认
`http://127.0.0.1:8889`：

```bash
BACKEND_URL=http://127.0.0.1:9000 bun run dev
PORT=9999 bun run dev          # 改前端端口
```

## 构建

```bash
bun run build        # 产出 dist/（Go 后端探测到 dist/ 后直接挂载）
bun run typecheck    # tsc --noEmit
```

产物为相对路径引用（`./chunk-*.js`），可挂在任意子路径下；当前由 Go 后端挂根路径。

## 部署

容器镜像构建在根目录 `deploy/Dockerfile`：先 `bun run build` 产出 `dist/`，再与 Go 后端
一起打进镜像，后端把 `dist/` 挂到非 API 路径上。页面本身不鉴权（静态资源），所有数据
接口（含 `/admin/*`）仍受网关 api_key 保护；供应商数据存后端 SQLite（`data/proxy.db`），
容器部署时挂载 `./data:/app/data` 持久化。
