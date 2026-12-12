import { describe, expect, test } from "bun:test";
import { buildForwardHeaders, resolveUpstreamTarget } from "../../server/utils/backend-proxy";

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
