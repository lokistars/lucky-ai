# lucky-ai

OpenAI 兼容 LLM 网关：下游应用一律用标准 OpenAI 格式调用，proxy 负责把请求
**转发/翻译**到各家大模型，并返回统一的标准 OpenAI 响应。前端是一个轻量调试页
（模型列表 / 连通性探测），由 Go 后端直接挂载服务。

## 目录结构

```
├── backend/                  Go 后端（网关本体）
│   ├── cmd/proxy/            入口
│   ├── internal/
│   │   ├── config/           TOML 配置 + ${ENV} 展开
│   │   ├── store/            SQLite 存储（供应商持久化，纯 Go 驱动无 CGO）
│   │   ├── provider/         上游适配器：openai-compat 透传 + 手写 Translator（claude/gemini/wencore）
│   │   └── server/           OpenAI 兼容 HTTP 层（chat/completions + models + SSE）+ 前端静态挂载
│   ├── config.example.toml   配置模板（本地运行复制为 config.toml）
│   └── README.md             网关详细文档（路由/鉴权/重试/日志等）
├── frontend/                 前端（React 19 + TS + Tailwind，Bun 全栈：dev server + 构建）
│   ├── src/                  管理页源码（供应商增删改 + 模型列表）
│   └── dist/                 bun build.ts 产物（构建镜像时生成，不提交）
├── data/                     SQLite 数据库（本地运行生成，不提交；容器内挂载持久化）
├── deploy/
│   ├── Dockerfile            多阶段：前端构建 + 后端构建，合并为单镜像
│   └── docker-compose.yml    本地/服务器部署
└── devloop.yml               内网打包循环配置（不提交）
```

## 快速开始

### Docker（前后端一体）

```bash
cp backend/config.example.toml backend/config.toml   # 上游供应商可在管理页配置
mkdir -p logs data && chown 10001:10001 logs data
# 首次部署：config 里的 [[providers]] 作为种子导入 SQLite，并自动生成默认 API Key
# 之后一律在管理页维护供应商与 Keys，即时生效，无需重启
docker compose -f deploy/docker-compose.yml up -d
# 网关：  http://127.0.0.1:8889/v1/chat/completions
# 管理页：http://127.0.0.1:8889/ui/（首次打开需登录：账号 lucky，密码见启动日志或环境变量）
#   路径前缀可在 config.toml 用 server.web_base_url 配置（默认 ui，即 /ui/）
```

### 本地开发

```bash
# 后端（backend/ 目录内）
export DEEPSEEK_API_KEY=sk-...
go run ./cmd/proxy -config config.toml    # 监听 :8889

# 前端（frontend/ 目录内，另一个终端）
bun install
bun run dev                                # http://127.0.0.1:8887，/v1 与 /admin 代理到 8889
```

后端启动时若找到 `frontend/dist`，会把调试页挂到非 API 路径；找不到则仅提供 API
（日志会有 `frontend dist not found` 提示，属正常）。

## 开发约定

- 源码（Go 与 TypeScript）禁止实现注释；设计决定记录在 [docs/adr/](docs/adr/README.md)，
  待修复技术债记录在 [docs/issues/](docs/issues/README.md)。
- 注释禁令使用 ratchet lint，基线为 `.commentlint-baseline.json`（只允许下调）：
  - 后端：`cd backend && go test ./...`（含 `internal/commentlint`）
  - 前端：`cd frontend && bun run lint:comments`

## 说明

- 网关的完整行为文档见 [backend/README.md](backend/README.md)。
- **供应商在管理页维护**：首次启动把 config.toml 的 `[[providers]]` 种子导入 SQLite
  （`backend/data/proxy.db`），之后以数据库为准；管理页保存即热生效，不重启。
- **Keys 在管理页维护**：下游 API Key 及其可用模型白名单存 SQLite `api_keys` 表；
  每个 Key 可单独选择允许调用的模型（不选 = 全部模型）。`/v1/models` 按 Key 过滤，
  未授权模型返回 403。配置文件不再有 `api_key`。
- **管理台登录（JWT）**：账号固定为 `lucky`；密码优先读环境变量
  `LUCKY_ADMIN_PASSWORD`（兼容 `ADMIN_PASSWORD`），未设置时每次启动随机生成 8 位字母+数字
  密码并打印在启动日志（`admin login password generated` 一行）。登录后前端通过
  `Authorization: Bearer <jwt>` 调用 `/admin/*`，并发 SSE 通过登录时下发的 HttpOnly Cookie
  鉴权；JWT 默认有效期 3 天（72 小时），注销即时吊销。未设置 `LUCKY_JWT_SECRET`（兼容
  `JWT_SECRET`）时签名密钥每次启动随机生成，重启后需重新登录。`/v1/*` 数据接口仍受 API Key 保护。
- 用量明细默认保留 90 天（启动时与每 24 小时清理一次），可在管理台右下角「设置」修改
  （存 SQLite，优先于 `config.toml` 的 `[usage] retention_days`）。
- 前端构建与依赖管理用 Bun（`bun.lock` 锁定版本），镜像内用 `oven/bun` 镜像构建。
- 镜像构建与推送走 devloop（`devloop.yml`），与 imk 系列共用 Harbor。
