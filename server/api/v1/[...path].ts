import { buildForwardHeaders, resolveUpstreamTarget } from "../../utils/backend-proxy";

export default defineEventHandler(async (event) => {
  setResponseHeader(event, "Cache-Control", "no-store");
  setResponseHeader(event, "Referrer-Policy", "no-referrer");
  const unavailable = () => {
    setResponseStatus(event, 503);
    return { error: { code: "service_unavailable" } };
  };

  const config = useRuntimeConfig(event);
  const target = resolveUpstreamTarget(String(config.backendApi), event.path);
  if (!target) return unavailable();

  // Forward only the headers the portal API needs, never client-supplied proxy headers.
  // 只转发门户接口所需的请求头，绝不转发客户端提供的代理请求头。
  const headers = buildForwardHeaders({
    getHeader: (name) => getRequestHeader(event, name),
    peerAddress: event.node?.req?.socket?.remoteAddress,
    proxySecret: String(config.backendProxySecret ?? ""),
    trustEdgeOneIp: String(config.trustEdgeoneIp) === "true",
  });

  try {
    const carriesBody = ["POST", "PUT", "PATCH", "DELETE"].includes(event.method);
    return await sendProxy(event, target.href, {
      fetchOptions: {
        method: event.method,
        headers,
        body: carriesBody ? getRequestWebStream(event) : undefined,
        duplex: carriesBody ? "half" : undefined,
        redirect: "manual",
        signal: AbortSignal.timeout(15_000),
      },
      onResponse: () => setResponseHeader(event, "Cache-Control", "no-store"),
    });
  } catch {
    if (event.node?.res?.headersSent) throw createError({ statusCode: 503 });
    return unavailable();
  }
});
