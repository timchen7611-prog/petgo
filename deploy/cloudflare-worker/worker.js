/**
 * Cloudflare Worker 边缘代理网关（不休眠）
 * 作用：
 * 1. 作为统一、不休眠的 HTTPS 边缘入口，将请求透明代理到 Render / Hugging Face Spaces 上的 Go 后端；
 * 2. 如主后端失败（如冷启动/5xx），自动故障转移到备用后端；
 * 3. 支持 Cron Trigger 定时探测健康检查接口，尽量减少免费容器休眠。
 *
 * 需在 Worker 环境变量中配置：
 * - PRIMARY_ORIGIN: 主后端地址，例如 https://wangmiao-pet-backend.onrender.com
 * - FALLBACK_ORIGIN: 可选备用后端地址，例如 https://<user>-wangmiao-pet-backend.hf.space
 */
export default {
  async fetch(request, env) {
    const primary = (env.PRIMARY_ORIGIN || "").replace(/\/+$/, "");
    const fallback = (env.FALLBACK_ORIGIN || "").replace(/\/+$/, "");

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

    const url = new URL(request.url);
    const targets = [primary, fallback].filter(Boolean);
    let lastError = null;

    for (const origin of targets) {
      try {
        const targetUrl = origin + url.pathname + url.search;
        const headers = new Headers(request.headers);
        headers.set("X-Forwarded-Host", url.host);
        headers.set("X-Forwarded-Proto", url.protocol.replace(":", ""));
        headers.delete("host");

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
