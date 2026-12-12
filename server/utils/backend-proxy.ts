import { isIP } from "node:net";

const FORWARDED_REQUEST_HEADERS = [
  "accept",
  "content-type",
  "content-length",
  "cookie",
  "origin",
  "x-xca-auth-operation",
  "x-xca-expected-user",
] as const;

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
    if (target.origin !== upstream.origin || !target.pathname.startsWith("/api/v1/")) {
      return null;
    }
    return target;
  } catch {
    return null;
  }
}

export interface ForwardHeaderInput {
  getHeader: (name: string) => string | undefined;
  peerAddress?: string;
  proxySecret?: string;
  trustEdgeOneIp: boolean;
}

// Builds allowlisted upstream headers, injecting the server-only proxy secret and trusted client IP.
// 构建白名单上游请求头，仅注入服务端私有的代理密钥与受信任边界校验后的客户端 IP。
export function buildForwardHeaders(input: ForwardHeaderInput): Record<string, string> {
  const headers: Record<string, string> = {};
  for (const name of FORWARDED_REQUEST_HEADERS) {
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
