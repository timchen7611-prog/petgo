/**
 * Cloudflare Worker 边缘代理网关（不休眠，支持 HTTP 与 WebSocket 透传）
 * 作用：
 * 1. 作为统一、不休眠的 HTTPS/WSS 边缘入口，将请求透明代理到 Codespaces / Render / 自建 Go 后端；
 * 2. 支持 WebSocket Upgrade 握手透明转发（/admin-api/im/ws、/admin-api/consultations/:id/ws）；
 * 3. 如主后端失败（如冷启动/5xx），自动故障转移到备用后端；
 * 4. 提供 /gateway/status 诊断节点状态，并支持 Cron Trigger 定时保活。
 */
export default {
  async fetch(request, env) {
    const primary = (env.PRIMARY_ORIGIN || "").replace(/\/+$/, "");
    const fallback = (env.FALLBACK_ORIGIN || "").replace(/\/+$/, "");
    const url = new URL(request.url);

    if (url.pathname === "/gateway/status") {
      return new Response(
        JSON.stringify({
          status: "UP",
          websocket: true,
          primaryOrigin: primary || null,
          fallbackOrigin: fallback || null,
        }),
        { status: 200, headers: { "content-type": "application/json; charset=utf-8", "access-control-allow-origin": "*" } }
      );
    }

    if (!primary && !fallback) {
      return new Response(
        JSON.stringify({
          code: 500,
          msg: "尚未配置 PRIMARY_ORIGIN / FALLBACK_ORIGIN 后端地址",
          data: null,
        }),
        { status: 500, headers: { "content-type": "application/json; charset=utf-8" } }
      );
    }

    const targets = [primary, fallback].filter(Boolean);
    const isWebSocket = (request.headers.get("Upgrade") || "").toLowerCase() === "websocket";
    let lastError = null;

    for (const origin of targets) {
      try {
        const targetUrl = origin + url.pathname + url.search;
        const headers = new Headers(request.headers);
        headers.set("X-Forwarded-Host", url.host);
        headers.set("X-Forwarded-Proto", url.protocol.replace(":", ""));
        headers.delete("host");

        if (isWebSocket) {
          const wsResp = await fetch(targetUrl, {
            method: "GET",
            headers,
          });
          if (wsResp.status === 101 || targets.length === 1) {
            return wsResp;
          }
          lastError = `ws upstream ${origin} status ${wsResp.status}`;
          continue;
        }

        const init = {
          method: request.method,
          headers,
          redirect: "manual",
        };
        if (request.method !== "GET" && request.method !== "HEAD") {
          init.body = request.body;
        }

        const resp = await fetch(targetUrl, init);
        if (resp.status < 502 || targets.length === 1) {
          return resp;
        }
        lastError = `upstream ${origin} status ${resp.status}`;
      } catch (err) {
        lastError = String(err);
      }
    }

    return new Response(
      JSON.stringify({ code: 502, msg: "后端服务暂不可用: " + lastError, data: null }),
      { status: 502, headers: { "content-type": "application/json; charset=utf-8" } }
    );
  },

  async scheduled(_event, env, ctx) {
    const targets = [env.PRIMARY_ORIGIN, env.FALLBACK_ORIGIN]
      .filter(Boolean)
      .map((u) => u.replace(/\/+$/, "") + "/admin-api/actuator/health");

    ctx.waitUntil(
      Promise.allSettled(
        targets.map((url) =>
          fetch(url, { method: "GET", headers: { "user-agent": "cf-worker-keepalive" } })
        )
      )
    );
  },
};
