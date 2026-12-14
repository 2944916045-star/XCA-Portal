import { isIP } from "node:net";
import {
  getRequestWebStream,
  type H3Event,
  removeResponseHeader,
  sendProxy,
  setResponseHeader,
  setResponseStatus,
} from "h3";

const METADATA: Record<string, string> = {
  "/.well-known/openid-configuration": "/api/v1/oidc/openid-configuration",
  "/.well-known/oauth-authorization-server": "/api/v1/oidc/oauth-authorization-server",
};
const PUBLIC_ENDPOINTS = [...Object.values(METADATA), "/api/v1/oidc/jwks"];
const CLIENT_ENDPOINTS = ["/api/v1/oidc/token", "/api/v1/oidc/userinfo", "/api/v1/oidc/revoke"];
const PUBLIC_HEADERS = ["accept", "content-type", "content-length", "origin"];
const CLIENT_HEADERS = [...PUBLIC_HEADERS, "authorization"];
const BROWSER_HEADERS = [
  ...PUBLIC_HEADERS,
  "cookie",
  "x-xca-auth-operation",
  "x-xca-expected-user",
];
const PULSE_DISPLAY_HEADERS = [...BROWSER_HEADERS, "x-xca-pulse-display"];
const PULSE_DISPLAY_ROUTE = /^\/api\/v1\/activities\/[^/]+\/pulse\/display$/;
const RESPONSE_HEADERS: Record<string, true> = {
  allow: true,
  "content-disposition": true,
  "content-security-policy": true,
  "content-type": true,
  location: true,
  pragma: true,
  "retry-after": true,
  "www-authenticate": true,
  "x-content-type-options": true,
  "x-frame-options": true,
  "x-xca-passkey-operation-outcome": true,
};

export function oidcMetadataTarget(path: string) {
  const name = path.split("?", 1)[0] ?? "";
  return Object.hasOwn(METADATA, name) ? METADATA[name] : undefined;
}

function requestHeaders(pathname: string) {
  if (CLIENT_ENDPOINTS.includes(pathname)) return CLIENT_HEADERS;
  if (PUBLIC_ENDPOINTS.includes(pathname)) return PUBLIC_HEADERS;
  return PULSE_DISPLAY_ROUTE.test(pathname) ? PULSE_DISPLAY_HEADERS : BROWSER_HEADERS;
}

// Resolves and validates a same-origin /api/v1/ upstream URL while blocking path traversal.
// 解析并校验同源 /api/v1/ 上游目标地址，阻断路径穿越与非预期目标。
export function resolveUpstreamTarget(backendApi: string, eventPath: string): URL | null {
  try {
    const upstream = new URL(backendApi);
    if (
      !["http:", "https:"].includes(upstream.protocol) ||
      upstream.username ||
      upstream.password ||
      upstream.pathname !== "/" ||
      upstream.search ||
      upstream.hash ||
      !eventPath.startsWith("/api/v1/")
    ) {
      return null;
    }
    const target = new URL(eventPath, upstream);
    // Go and the proxy must classify the same unescaped, canonical path.
    // Go 与代理必须按相同的未转义规范路径选择凭据。
    if (
      target.origin !== upstream.origin ||
      target.pathname !== eventPath.split("?", 1)[0] ||
      target.pathname.includes("%") ||
      target.pathname.includes("//") ||
      eventPath.includes("#")
    ) {
      return null;
    }
    return target;
  } catch {
    return null;
  }
}

export interface ForwardHeaderInput {
  pathname: string;
  getHeader: (name: string) => string | undefined;
  peerAddress?: string;
  proxySecret?: string;
  trustEdgeOneIp: boolean;
}

// Builds allowlisted upstream headers, injecting the server-only proxy secret and trusted client IP.
// 构建白名单上游请求头，仅注入服务端私有的代理密钥与受信任边界校验后的客户端 IP。
export function buildForwardHeaders(input: ForwardHeaderInput): Record<string, string> {
  const headers: Record<string, string> = {};
  for (const name of requestHeaders(input.pathname)) {
    const value = input.getHeader(name);
    if (value) headers[name] = value;
  }
  const secret = String(input.proxySecret ?? "").trim();
  if (secret && !/[\r\n]/.test(secret)) {
    headers["x-xca-proxy-secret"] = secret;
  }
  const clientIp = input.trustEdgeOneIp
    ? input.getHeader("eo-connecting-ip")?.trim()
    : input.peerAddress?.trim();
  if (clientIp && isIP(clientIp)) {
    headers["x-forwarded-for"] = clientIp;
  }
  return headers;
}

interface ProxyConfig {
  backendApi: string;
  backendProxySecret: string;
  trustEdgeoneIp: string | boolean;
}

function protectResponse(event: H3Event) {
  setResponseHeader(event, "Cache-Control", "no-store");
  setResponseHeader(event, "Referrer-Policy", "no-referrer");
}

// Keep the original query only in the upstream target, not in H3 error and response hooks.
// 仅为上游保留原始查询，避免 H3 在处理错误和响应时记录退出提示。
function redactProxyQuery(event: H3Event) {
  const end = event.path.indexOf("?");
  if (end < 0) return;
  const pathname = event.path.slice(0, end);
  event._path = pathname;
  event.node.req.url = pathname;
  event.node.req.originalUrl = pathname;
  event.web = undefined;
}

export async function sendBackendProxy(
  event: H3Event,
  config: ProxyConfig,
  path = event.node.req.url ?? event.path,
) {
  redactProxyQuery(event);
  protectResponse(event);
  const unavailable = () => {
    setResponseStatus(event, 503, "Service Unavailable");
    return { error: { code: "service_unavailable" } };
  };
  const target = resolveUpstreamTarget(config.backendApi, path);
  if (!target) return unavailable();

  const headers = buildForwardHeaders({
    pathname: target.pathname,
    getHeader: (name) => event.headers.get(name) ?? undefined,
    peerAddress: event.node.req.socket?.remoteAddress,
    proxySecret: config.backendProxySecret,
    trustEdgeOneIp: String(config.trustEdgeoneIp) === "true",
  });
  const allowlisted = requestHeaders(target.pathname);
  const browser = allowlisted === BROWSER_HEADERS || allowlisted === PULSE_DISPLAY_HEADERS;
  try {
    const body = getRequestWebStream(event);
    // Unlike proxyRequest, sendProxy does not merge the incoming headers back into the request.
    // 使用 sendProxy，避免 proxyRequest 将已剔除的请求头合并回上游请求。
    return await sendProxy(event, target.href, {
      fetchOptions: {
        method: event.method,
        headers,
        body,
        duplex: body ? "half" : undefined,
        redirect: "manual",
        signal: AbortSignal.timeout(15_000),
      },
      onResponse(event, response) {
        for (const name of response.headers.keys()) {
          if (Object.hasOwn(RESPONSE_HEADERS, name) || (name === "set-cookie" && browser)) continue;
          removeResponseHeader(event, name);
        }
        protectResponse(event);
      },
    });
  } catch {
    if (event.node.res.headersSent) return event.node.res.destroy();
    removeResponseHeader(event, "location");
    removeResponseHeader(event, "set-cookie");
    return unavailable();
  }
}
