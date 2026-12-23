import { serve } from "bun";

// Bun 全栈开发服务器：/v1、/admin 等网关接口代理到 Go 后端，
// 其余路径交给前端单页应用（HTML imports + HMR）。
// 启动：bun --hot serve.ts（--hot 让本文件改动时自动重启；前端模块由 development.hmr 热更）。
const BACKEND_URL = process.env.BACKEND_URL ?? "http://127.0.0.1:8889";
const PORT = Number(process.env.PORT ?? 8887);

async function proxy(request: Request): Promise<Response> {
  const url = new URL(request.url);
  const target = `${BACKEND_URL}${url.pathname}${url.search}`;

  const headers = new Headers(request.headers);
  headers.delete("host");
  headers.delete("connection");

  const init: RequestInit = {
    method: request.method,
    headers,
    signal: request.signal,
  };
  if (request.method !== "GET" && request.method !== "HEAD") {
    init.body = await request.arrayBuffer();
  }

  try {
    const response = await fetch(target, init);
    const outHeaders = new Headers(response.headers);
    // SSE 需要逐块透传，去掉可能误导浏览器/代理的头部。
    outHeaders.delete("content-length");
    outHeaders.delete("content-encoding");
    outHeaders.set("Cache-Control", "no-cache");
    return new Response(response.body, {
      status: response.status,
      statusText: response.statusText,
      headers: outHeaders,
    });
  } catch (error) {
    return Response.json(
      {
        error: {
          code: "PROXY_ERROR",
          message: `无法连接后端 ${BACKEND_URL}: ${error instanceof Error ? error.message : String(error)}`,
        },
      },
      { status: 502 },
    );
  }
}

const index = (await import("./index.html")).default;

const server = serve({
  port: PORT,
  hostname: "0.0.0.0",
  routes: {
    "/v1/*": proxy,
    "/admin/*": proxy,
    "/llm_ping": proxy,
    "/healthz": proxy,
    "/*": index,
  },
  // 长任务（LLM 流式输出）期间避免空闲连接被关闭。
  idleTimeout: 255,
  development: process.env.NODE_ENV !== "production" && {
    hmr: true,
    // console 转发会把浏览器端 ResizeObserver 等无害内部日志刷到终端；
    // 需要看浏览器日志时开 DevTools 即可。
    console: false,
  },
});

console.log(`🚀 前端 dev server: ${server.url}（网关接口代理到 ${BACKEND_URL}）`);
