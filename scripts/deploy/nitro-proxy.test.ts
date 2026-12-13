import { describe, expect, test } from "bun:test";
import { once } from "node:events";
import { createServer, type Server } from "node:http";
import { createApp, defineEventHandler, toWebHandler } from "h3";
import protectPage from "../../server/middleware/account-center";
import {
  buildForwardHeaders,
  oidcMetadataTarget,
  resolveUpstreamTarget,
  sendBackendProxy,
} from "../../server/utils/backend-proxy";

async function relay(upstream: Server, request: Request) {
  upstream.listen(0, "127.0.0.1");
  try {
    await once(upstream, "listening");
    const address = upstream.address();
    if (!address || typeof address === "string") throw new Error("Missing upstream port");
    const config = {
      backendApi: `http://127.0.0.1:${address.port}`,
      backendProxySecret: "server-only",
      trustEdgeoneIp: false,
    };
    const app = createApp().use(defineEventHandler((event) => sendBackendProxy(event, config)));
    return await toWebHandler(app)(request);
  } finally {
    upstream.close();
  }
}

describe("Nitro backend proxy security boundaries", () => {
  test("resolveUpstreamTarget accepts valid /api/v1/ paths and blocks traversal or non-api routes", () => {
    const valid = resolveUpstreamTarget("https://api.xcac.net", "/api/v1/auth/session");
    expect(valid?.href).toBe("https://api.xcac.net/api/v1/auth/session");

    expect(resolveUpstreamTarget("https://api.xcac.net", "/healthz")).toBeNull();
    expect(resolveUpstreamTarget("https://api.xcac.net", "/readyz")).toBeNull();
    expect(resolveUpstreamTarget("https://api.xcac.net", "/api/v1/../../healthz")).toBeNull();
    expect(resolveUpstreamTarget("https://api.xcac.net/prefix", "/api/v1/auth/session")).toBeNull();
    expect(
      resolveUpstreamTarget("https://user:pass@api.xcac.net", "/api/v1/auth/session"),
    ).toBeNull();
    expect(resolveUpstreamTarget("ftp://api.xcac.net", "/api/v1/auth/session")).toBeNull();
  });

  test("interaction pages are not cacheable, embeddable or a referrer source", async () => {
    const app = createApp()
      .use(protectPage)
      .use(defineEventHandler(() => "page"));
    const request = toWebHandler(app);
    for (const path of ["/auth/consent?request=opaque", "/auth/logout/?request=opaque"]) {
      const response = await request(new Request(`https://portal.xcac.net${path}`));
      expect(response.headers.get("cache-control")).toContain("no-store");
      expect(response.headers.get("referrer-policy")).toBe("no-referrer");
      expect(response.headers.get("content-security-policy")).toContain("frame-ancestors 'none'");
      expect(response.headers.get("x-frame-options")).toBe("DENY");
    }
    const publicPage = await request(new Request("https://portal.xcac.net/about"));
    expect(publicPage.headers.has("cache-control")).toBe(false);
  });

  test("only exact metadata resources bypass the portal API prefix", () => {
    for (const name of ["openid-configuration", "oauth-authorization-server"]) {
      expect(oidcMetadataTarget(`/.well-known/${name}?ignored=1`)).toBe(`/api/v1/oidc/${name}`);
      expect(oidcMetadataTarget(`/.well-known/${name}/extra`)).toBeUndefined();
    }
    expect(oidcMetadataTarget("/.well-known/token")).toBeUndefined();
    for (const path of ["%74oken", "x/../token", "%2e/token", "/token", "token#other"]) {
      expect(resolveUpstreamTarget("https://api.xcac.net", `/api/v1/oidc/${path}`)).toBeNull();
    }
  });

  test("client, discovery and browser requests do not share credentials", () => {
    const incoming: Record<string, string> = {
      cookie: "session=private",
      authorization: "Bearer private",
      "x-xca-expected-user": "browser-account",
      origin: "https://portal.xcac.net",
    };
    const forward = (pathname: string) =>
      buildForwardHeaders({
        pathname,
        getHeader: (name) => incoming[name],
        trustEdgeOneIp: false,
      });
    for (const route of ["token", "userinfo", "revoke"]) {
      const headers = forward(`/api/v1/oidc/${route}`);
      expect(headers.authorization).toBe(incoming.authorization);
      expect(headers.cookie).toBeUndefined();
      expect(headers["x-xca-expected-user"]).toBeUndefined();
      expect(headers.origin).toBe(incoming.origin);
    }
    for (const route of ["jwks", "openid-configuration", "oauth-authorization-server"]) {
      expect(forward(`/api/v1/oidc/${route}`)).toEqual({ origin: incoming.origin });
    }
    for (const route of ["auth/session", "admin/members", "oidc/decision", "oidc/token/extra"]) {
      const headers = forward(`/api/v1/${route}`);
      expect(headers.authorization).toBeUndefined();
      expect(headers.cookie).toBe(incoming.cookie);
      expect(headers["x-xca-expected-user"]).toBe(incoming["x-xca-expected-user"]);
    }
  });
});

describe("OIDC protocol relay", () => {
  test("H3 preserves redirect status and cookies without following or copying private headers", async () => {
    const visits: string[] = [];
    const upstream = createServer((request, response) => {
      visits.push(request.url ?? "");
      const { cookie, authorization, ...other } = request.headers;
      if (
        authorization ||
        other["x-xca-actor"] ||
        other["x-xca-proxy-secret"] !== "server-only" ||
        cookie !== "session=test"
      ) {
        response.writeHead(400).end();
        return;
      }
      response.writeHead(303, {
        Location: "/should-not-be-visited?code=abc%2B123",
        "Set-Cookie": ["interaction=one; HttpOnly", "another=two; HttpOnly"],
        "X-XCA-Proxy-Secret": other["x-xca-proxy-secret"],
        "Cache-Control": "public",
        "Referrer-Policy": "unsafe-url",
      });
      response.end();
    });
    const response = await relay(
      upstream,
      new Request("https://portal.xcac.net/api/v1/oidc/authorize?state=x%2By", {
        headers: { cookie: "session=test", authorization: "Bearer x", "x-xca-actor": "forged" },
      }),
    );
    expect(visits).toEqual(["/api/v1/oidc/authorize?state=x%2By"]);
    expect(response.status).toBe(303);
    expect(response.headers.get("location")).toBe("/should-not-be-visited?code=abc%2B123");
    expect(response.headers.getSetCookie()).toEqual([
      "interaction=one; HttpOnly",
      "another=two; HttpOnly",
    ]);
    expect(response.headers.get("cache-control")).toBe("no-store");
    expect(response.headers.get("referrer-policy")).toBe("no-referrer");
    expect(response.headers.has("x-xca-proxy-secret")).toBe(false);
  });

  test("token requests keep form bytes and a Basic challenge without forwarding cookies", async () => {
    const form = "grant_type=authorization_code&code=one%2Btwo";
    const upstream = createServer(async (request, response) => {
      let body = "";
      for await (const chunk of request) body += chunk;
      if (
        request.method !== "POST" ||
        body !== form ||
        request.headers["content-type"] !== "application/x-www-form-urlencoded" ||
        request.headers.authorization !== "Basic dGVzdDp0ZXN0" ||
        request.headers.cookie
      ) {
        response.writeHead(400).end();
        return;
      }
      response.writeHead(401, {
        "Content-Type": "application/json",
        "WWW-Authenticate": 'Basic realm="oidc"',
        "Set-Cookie": "session=unexpected",
      });
      response.end('{"error":"invalid_client"}');
    });
    const response = await relay(
      upstream,
      new Request("https://portal.xcac.net/api/v1/oidc/token", {
        method: "POST",
        headers: {
          "content-type": "application/x-www-form-urlencoded",
          authorization: "Basic dGVzdDp0ZXN0",
          cookie: "session=private",
        },
        body: form,
      }),
    );
    expect(response.status).toBe(401);
    expect(response.headers.get("www-authenticate")).toBe('Basic realm="oidc"');
    expect(response.headers.has("set-cookie")).toBe(false);
    expect(await response.json()).toEqual({ error: "invalid_client" });
  });
});

describe("Nitro trusted forwarding", () => {
  test("buildForwardHeaders strips forged proxy headers and injects server-only secret", () => {
    const incoming: Record<string, string> = {
      accept: "application/json",
      "content-type": "application/json",
      cookie: "__Host-xca_session=abc",
      origin: "https://portal.xcac.net",
      "x-xca-auth-operation": "11111111-1111-4111-8111-111111111111",
      "x-xca-expected-user": "11111111-1111-4111-8111-111111111110",
      "x-xca-actor": "another-account",
      "x-xca-correlation-id": "client-generated",
      "x-forwarded-for": "1.2.3.4, 5.6.7.8",
      "x-real-ip": "9.9.9.9",
      forwarded: "for=9.9.9.9",
      "x-xca-proxy-secret": "attacker-forged-secret",
      "eo-connecting-ip": "198.51.100.77",
    };

    const headers = buildForwardHeaders({
      pathname: "/api/v1/auth/session",
      getHeader: (name) => incoming[name],
      peerAddress: "127.0.0.1",
      proxySecret: "real-server-secret",
      trustEdgeOneIp: false,
    });

    expect(headers.origin).toBe("https://portal.xcac.net");
    expect(headers.cookie).toBe("__Host-xca_session=abc");
    expect(headers["x-xca-auth-operation"]).toBe("11111111-1111-4111-8111-111111111111");
    expect(headers["x-xca-expected-user"]).toBe(incoming["x-xca-expected-user"]);
    expect(headers["x-xca-actor"]).toBeUndefined();
    expect(headers["x-xca-correlation-id"]).toBeUndefined();
    expect(headers["x-xca-proxy-secret"]).toBe("real-server-secret");
    // When trustEdgeOneIp is false, eo-connecting-ip and forged x-forwarded-for are ignored.
    expect(headers["x-forwarded-for"]).toBe("127.0.0.1");
    expect(headers["x-real-ip"]).toBeUndefined();
    expect(headers.forwarded).toBeUndefined();
  });

  test("buildForwardHeaders enforces eo-connecting-ip trust boundary and rejects spoofed values", () => {
    const valid = buildForwardHeaders({
      pathname: "/api/v1/auth/session",
      getHeader: (name) =>
        ({
          "eo-connecting-ip": "198.51.100.42",
          "x-forwarded-for": "203.0.113.9",
        })[name],
      peerAddress: "127.0.0.1",
      trustEdgeOneIp: true,
    });
    expect(valid["x-forwarded-for"]).toBe("198.51.100.42");

    const spoofed = buildForwardHeaders({
      pathname: "/api/v1/auth/session",
      getHeader: (name) =>
        ({
          "eo-connecting-ip": "198.51.100.42, 203.0.113.9",
          "x-forwarded-for": "203.0.113.9",
        })[name],
      peerAddress: "127.0.0.1",
      trustEdgeOneIp: true,
    });
    expect(spoofed["x-forwarded-for"]).toBeUndefined();
  });
});
