import type { operations } from "../../backend/api/openapi.generated";
import { buildForwardHeaders, resolveUpstreamTarget } from "../utils/backend-proxy";

type Capabilities =
  operations["getPasskeyCapabilities"]["responses"][200]["content"]["application/json"];

export default defineEventHandler(async (event) => {
  setResponseHeader(event, "Cache-Control", "no-store");
  const notFound = () => createError({ statusCode: 404, statusMessage: "Not Found" });
  if (String(useRuntimeConfig(event).passkeyQa) !== "true") throw notFound();

  // Ask the Go upstream directly instead of re-entering this server, so a page render never
  // depends on the portal's own public origin and the shared proxy secret stays server-side.
  // 直接查询 Go 上游而不回环请求本服务，页面渲染不依赖门户公开地址，共享代理密钥不离开服务端。
  const config = useRuntimeConfig(event);
  const target = resolveUpstreamTarget(
    String(config.backendApi),
    "/api/v1/auth/passkeys/capabilities",
  );
  const capabilities = target
    ? await $fetch<Capabilities>(target.href, {
        headers: buildForwardHeaders({
          pathname: target.pathname,
          getHeader: (name) => event.headers.get(name) ?? undefined,
          peerAddress: event.node?.req?.socket?.remoteAddress,
          proxySecret: String(config.backendProxySecret ?? ""),
          trustEdgeOneIp: String(config.trustEdgeoneIp) === "true",
        }),
        redirect: "error",
        retry: 0,
        timeout: 5_000,
      }).catch(() => undefined)
    : undefined;
  if (
    typeof capabilities?.management !== "boolean" ||
    typeof capabilities.authentication !== "boolean"
  ) {
    throw createError({ statusCode: 503, statusMessage: "Passkey availability unavailable" });
  }
  const { management, authentication } = capabilities;
  if (!management && !authentication) throw notFound();
  return { management, authentication };
});
