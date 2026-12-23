# syntax=docker/dockerfile:1

# ---- 1. 前端构建：Bun 安装依赖 + bun build.ts（Bun.build）产出 dist ----

FROM 192.168.1.53:9010/oven/bun:1.5-slim AS frontend

WORKDIR /src
COPY frontend/package.json frontend/bun.lock ./
RUN bun install --frozen-lockfile
COPY frontend/ .
RUN bun run build

# ---- 2. 后端构建 ----

FROM 192.168.1.53:9010/library/golang:1.27-alpine AS build
WORKDIR /src
ENV CGO_ENABLED=0
ENV GOPROXY=https://goproxy.cn,direct,https://proxy.golang.com.cn,direct
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ .
RUN go build -trimpath -ldflags="-s -w" -o /proxy ./cmd/proxy

# ---- 3. 运行镜像：后端 + 前端 dist ----

FROM 192.168.1.53:9010/library/alpine:3.23
# tzdata 时区；ca-certificates 供对外 HTTPS 调用（DeepSeek 等上游）
RUN apk add --no-cache tzdata ca-certificates
ENV TZ=Asia/Shanghai
RUN addgroup -S -g 10001 app \
  && adduser -S -u 10001 -G app -H -s /sbin/nologin app
COPY --from=build /proxy /usr/local/bin/proxy
COPY --from=frontend /src/dist /app/dist

WORKDIR /app
RUN mkdir -p /app/etc /app/data /app/logs
RUN chown -R app:app /app
ENV CONFIG_PATH=/app/etc/config.toml

USER app
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/proxy"]
