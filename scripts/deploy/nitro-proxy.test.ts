import { describe, expect, test } from "bun:test";
import { once } from "node:events";
import { createServer, type IncomingMessage, type Server } from "node:http";
import { createApp, defineEventHandler, getRequestURL, type H3Event, toWebHandler } from "h3";
import protectPage from "../../server/middleware/account-center";
import {
  buildForwardHeaders,
  oidcMetadataTarget,
  resolveUpstreamTarget,
  sendBackendProxy,
} from "../../server/utils/backend-proxy";

async function relay(
  upstream: Server,
  request: Request,
  onAfterResponse?: (event: H3Event) => void,
) {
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
    const app = createApp({ onAfterResponse }).use(
      defineEventHandler((event) => sendBackendProxy(event, config)),
    );
    return await toWebHandler(app)(request);
  } finally {
    upstream.close();
  }
}

async function readForm(request: IncomingMessage) {
  let body = "";
  for await (const chunk of request) body += chunk;
  return body;
}

function expectPrivate(response: Response) {
  expect(response.headers.get("cache-control")).toBe("no-store");
  expect(response.headers.get("referrer-policy")).toBe("no-referrer");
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

  test("H3 cannot turn an escaped path into a credential-bearing OIDC route", async () => {
    let contacted = false;
    const upstream = createServer((_, response) => {
      contacted = true;
      response.writeHead(200).end();
    });
    const request = new Request("https://portal.xcac.net/api/v1/oidc/%74oken", {
      method: "POST",
      headers: { authorization: "Basic dGVzdDp0ZXN0" },
    });
    const response = await relay(upstream, request);
    expect(response.status).toBe(503);
    expect(contacted).toBe(false);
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
    expectPrivate(response);
    expect(response.headers.has("x-xca-proxy-secret")).toBe(false);
  });

  test("token requests keep form bytes and a Basic challenge without forwarding cookies", async () => {
    const form = "grant_type=authorization_code&code=one%2Btwo";
    const upstream = createServer(async (request, response) => {
      const body = await readForm(request);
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

describe("OIDC logout relay", () => {
  const path = "/api/v1/oidc/logout";
  const portal = "https://portal.xcac.net";
  const form =
    "id_token_hint=one.two.three&state=%2bA%2520%26%3D&post_logout_redirect_uri=https%3A%2F%2Frp.test%2F";

  for (const method of ["GET", "POST"]) {
    test(`${method} preserves logout bytes and relays the confirmation redirect`, async () => {
      const url = method === "GET" ? `${path}?${form}` : path;
      const visits: string[] = [];
      const upstream = createServer(async (request, response) => {
        visits.push(`${request.method} ${request.url} ${await readForm(request)}`);
        if (
          request.headers.cookie !== "session=device" ||
          request.headers.referer ||
          request.headers.authorization ||
          (method === "POST" &&
            request.headers["content-type"] !== "application/x-www-form-urlencoded")
        ) {
          response.writeHead(400).end();
          return;
        }
        response.writeHead(303, {
          Location: "/auth/logout#request=opaque",
          "Set-Cookie": "interaction=one; HttpOnly",
          "Server-Timing": 'trace;desc="one.two.three"',
        });
        response.end();
      });
      const request = new Request(portal + url, {
        method,
        headers: {
          cookie: "session=device",
          authorization: "Bearer private",
          referer: `${portal}${path}?${form}`,
          "content-type": "application/x-www-form-urlencoded",
        },
        body: method === "POST" ? form : undefined,
      });
      const response = await relay(upstream, request);
      expect(visits).toEqual([`${method} ${url} ${method === "POST" ? form : ""}`]);
      expect(response.status).toBe(303);
      expect(response.headers.get("location")).toBe("/auth/logout#request=opaque");
      expect(response.headers.get("set-cookie")).toBe("interaction=one; HttpOnly");
      expectPrivate(response);
      expect(response.headers.has("server-timing")).toBe(false);
    });
  }

  test.each(["GET", "POST"])(
    "%s duplicates reach Go unchanged while response hooks see only the path",
    async (method) => {
      const url = `${path}?${form}&%69d_token_hint=duplicate`;
      const body = method === "POST" ? "state=conflict" : undefined;
      const received: string[] = [];
      const urls: string[] = [];
      const upstream = createServer(async (request, response) => {
        received.push(`${request.url} ${await readForm(request)}`);
        response.writeHead(400, { "Content-Type": "application/json" });
        response.end('{"error":"invalid_request"}');
      });
      const request = new Request(portal + url, {
        method,
        body,
        headers: { "content-type": "application/x-www-form-urlencoded" },
      });
      const response = await relay(upstream, request, (event) => {
        urls.push(
          event.path,
          event.node.req.url ?? "",
          event.node.req.originalUrl ?? "",
          getRequestURL(event).href,
          event.web?.url?.href ?? "",
          event.web?.request?.url ?? "",
        );
      });
      expect(received).toEqual([`${url} ${body ?? ""}`]);
      expect(response.status).toBe(400);
      expect(await response.json()).toEqual({ error: "invalid_request" });
      expect(response.headers.has("location")).toBe(false);
      expectPrivate(response);
      expect(urls).toContain(path);
      expect(urls.join(" ")).not.toContain("?");
    },
  );

  test("a transport failure returns a generic error without exposing the hint", async () => {
    const upstream = createServer((request) => request.socket.destroy());
    const response = await relay(upstream, new Request(`${portal}${path}?${form}`));
    expect(response.status).toBe(503);
    expect(await response.json()).toEqual({ error: { code: "service_unavailable" } });
    expect(response.headers.has("location")).toBe(false);
    expectPrivate(response);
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

describe("Activity and Pulse proxy boundaries", () => {
  test("Pulse display header is scoped to display endpoints and CSV Content-Disposition is preserved", async () => {
    const incoming: Record<string, string> = {
      "x-xca-pulse-display": "display-secret-token",
      origin: "https://portal.xcac.net",
    };
    const displayHeaders = buildForwardHeaders({
      pathname: "/api/v1/activities/demo-slug/pulse/display",
      getHeader: (name) => incoming[name],
      trustEdgeOneIp: false,
    });
    expect(displayHeaders["x-xca-pulse-display"]).toBe("display-secret-token");

    const otherHeaders = buildForwardHeaders({
      pathname: "/api/v1/admin/activities",
      getHeader: (name) => incoming[name],
      trustEdgeOneIp: false,
    });
    expect(otherHeaders["x-xca-pulse-display"]).toBeUndefined();

    const upstream = createServer((_, response) => {
      response.writeHead(200, {
        "Content-Type": "text/csv; charset=utf-8",
        "Content-Disposition": 'attachment; filename="demo-registrations.csv"',
      });
      response.end("login_name\nalice\n");
    });
    const res = await relay(
      upstream,
      new Request("https://portal.xcac.net/api/v1/admin/activities/id/export?kind=registrations"),
    );
    expect(res.status).toBe(200);
    expect(res.headers.get("content-disposition")).toBe(
      'attachment; filename="demo-registrations.csv"',
    );
    expectPrivate(res);

    const app = createApp()
      .use(protectPage)
      .use(defineEventHandler(() => "page"));
    const request = toWebHandler(app);
    for (const path of [
      "/activities/demo/checkin",
      "/activities/demo/console",
      "/activities/demo/pulse",
    ]) {
      const pageRes = await request(new Request(`https://portal.xcac.net${path}`));
      expect(pageRes.headers.get("cache-control")).toBe("private, no-store");
      expect(pageRes.headers.get("referrer-policy")).toBe("no-referrer");
      expect(pageRes.headers.get("x-robots-tag")).toBe("noindex, nofollow");
    }
  });
});
