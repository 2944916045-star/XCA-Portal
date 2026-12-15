import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { once } from "node:events";
import { createServer } from "node:http";
import { resolve } from "node:path";
import { createInterface } from "node:readline";

const [output] = process.argv.slice(2);
if (!output || process.argv.length !== 3) throw new Error("Usage: node smoke-nitro.mjs <.output>");

const env = Object.fromEntries(
  Object.entries(process.env).filter(([name]) => !/^(NUXT_|NITRO_|NODE_OPTIONS$)/i.test(name)),
);
const portalOrigin = "https://portal.xcac.net";
const secret = "nitro-smoke-runtime-only";
const cookie = "__Host-xca_session=smoke";
const cookieHeader = `${cookie}; Path=/; HttpOnly; Secure; SameSite=Lax`;
const authPath = "/api/v1/auth";
const pagePath = "/auth/passkey";
const probePath = "/api/passkey-qa";

async function withNitro(overrides, check) {
  const server = spawn(process.execPath, ["server/index.mjs"], {
    cwd: resolve(output),
    env: {
      ...env,
      NODE_ENV: "production",
      NITRO_HOST: "127.0.0.1",
      NITRO_PORT: "0",
      NUXT_BACKEND_API: "disabled:",
      ...overrides,
    },
    stdio: ["ignore", "pipe", "inherit"],
  });
  const exited = once(server, "close");
  const lines = createInterface({ input: server.stdout });
  const timer = setTimeout(() => server.kill(), 30_000);
  try {
    const origin = await new Promise((ready, reject) => {
      lines.on("line", (line) => {
        const match = /^Listening on (http:\/\/127\.0\.0\.1:\d+)$/.exec(line);
        if (match) ready(match[1]);
      });
      exited.then(([code, signal]) => reject(new Error(`Nitro exited: ${code ?? signal}`)), reject);
    });
    clearTimeout(timer);
    await check((path, init) =>
      fetch(new URL(path, origin), { signal: AbortSignal.timeout(10_000), ...init }),
    );
  } finally {
    clearTimeout(timer);
    lines.close();
    server.kill();
    await exited;
  }
}

await withNitro({}, async (request) => {
  const about = await request("/about");
  assert.equal(about.status, 200, "/about");
  const html = await about.text();
  assert.match(html, /<h1\b[^>]*>\s*关于我们/, "MDC heading must be rendered on the server");
  assert.match(html, /<a\b[^>]*href="https:\/\/github\.com\/orgs\/XAUFE-CA\/repositories"/);
  const asset = /href="(\/_nuxt\/[^"<>]+\.css)"/.exec(html)?.[1];
  assert.ok(asset, "SSR must reference a built stylesheet");
  const style = await request(asset);
  assert.equal(style.status, 200, asset);
  assert.match(style.headers.get("content-type") ?? "", /^text\/css\b/);
  await style.body?.cancel();

  // Optional content stays consistent with what the bundle compiled: a legal page renders exactly
  // when its document array is nonempty, so a checkout without legal sources still builds and 404s.
  // 可选正文与产物保持一致：仅当文档数组非空时页面渲染，缺少法律文本的检出仍可构建并返回 404。
  for (const [path, document, heading] of [
    ["/privacy", "privacy", "Privacy Policy"],
    ["/terms", "terms", "Terms of Service"],
  ]) {
    const compiled = await request(`/api/documents/${document}`);
    assert.equal(compiled.status, 200, document);
    const entries = await compiled.json();
    const legal = await request(path, { headers: { Cookie: "xca-locale=en" } });
    assert.equal(legal.status, entries.length ? 200 : 404, path);
    if (!entries.length) {
      await legal.body?.cancel();
      continue;
    }
    const english = entries.find((entry) => entry.locale === "en");
    assert.ok(english, `Missing English content for ${path}`);
    const body = await legal.text();
    assert.match(body, new RegExp(`<h1\\b[^>]*>\\s*${heading}`));
    assert.equal(/role="note"/.test(body), english.status === "draft", `Draft notice on ${path}`);
    assert.match(body, /<h2\b/);
  }
  for (const path of [pagePath, probePath]) {
    const denied = await request(path);
    assert.equal(denied.status, 404, path);
    // Nitro marks 404 error responses no-cache; the page itself is marked no-store when served.
    assert.match(denied.headers.get("cache-control") ?? "", /^(no-store|no-cache)/, path);
    await denied.body?.cancel();
  }
  for (const path of [
    "/admin",
    "/admin/invitations",
    "/admin/members",
    "/admin/roles",
    "/admin/audit",
  ]) {
    const admin = await request(path, { headers: { Cookie: cookie } });
    assert.equal(admin.status, 200, path);
    assert.match(admin.headers.get("cache-control") ?? "", /no-store/, path);
    assert.match(admin.headers.get("x-robots-tag") ?? "", /noindex/, path);
    assert.equal(admin.headers.get("referrer-policy"), "no-referrer", path);
    assert.doesNotMatch(
      await admin.text(),
      /__Host-xca_session=smoke|#invite=|data-testid="invitation-secret"/,
    );
  }
  const offline = await request(`${authPath}/session`);
  assert.equal(offline.status, 503);
  assert.equal(offline.headers.get("cache-control"), "no-store");
  assert.deepEqual(await offline.json(), { error: { code: "service_unavailable" } });
});

// A loopback upstream deliberately does not implement authentication. This isolates the SSR
// runtime, the proxy's HTTP contract and the handling of independently deployed Go switches.
let capabilities = { management: false, authentication: false };
const requests = [];
const upstream = createServer(async (request, response) => {
  let body = "";
  for await (const chunk of request) body += chunk;
  requests.push({ path: request.url, headers: request.headers, method: request.method, body });
  response.setHeader("Content-Type", "application/json");
  if (request.headers["x-xca-proxy-secret"] !== secret) response.writeHead(403).end("{}");
  else if (request.url === `${authPath}/passkeys/capabilities` && capabilities) {
    response.end(JSON.stringify(capabilities));
  } else if (request.url === `${authPath}/logout` && request.headers.origin === portalOrigin) {
    response.setHeader("Set-Cookie", cookieHeader);
    response.writeHead(204).end();
  } else response.writeHead(403).end(JSON.stringify({ error: { code: "invalid_request" } }));
});
upstream.listen(0, "127.0.0.1");
await once(upstream, "listening");
try {
  await withNitro(
    {
      NUXT_BACKEND_API: `http://127.0.0.1:${upstream.address().port}`,
      NUXT_BACKEND_PROXY_SECRET: secret,
      NUXT_PASSKEY_QA: "true",
    },
    async (request) => {
      const hidden = await request(pagePath);
      assert.equal(hidden.status, 404, "QA opted in, Go switches disabled");
      await hidden.body?.cancel();
      for (const [management, authentication] of [
        [true, false],
        [false, true],
        [true, true],
      ]) {
        capabilities = { management, authentication };
        const probe = await request(probePath);
        assert.equal(probe.status, 200);
        assert.equal(probe.headers.get("cache-control"), "no-store");
        assert.deepEqual(await probe.json(), capabilities);
        const page = await request(pagePath);
        assert.equal(page.status, 200);
        assert.equal(page.headers.get("cache-control"), "no-store");
        assert.match(page.headers.get("x-robots-tag") ?? "", /noindex/);
        const html = await page.text();
        assert.match(html, /<h1 id="passkey-qa-title"/);
        // Before hydration, neither the session nor the browser's write capabilities are known.
        // 客户端接管前，会话和浏览器的写入能力均未确认。
        assert.match(
          html,
          /data-testid="qa-status"\s+data-status="unknown"/,
          "SSR session pending",
        );
        assert.match(html, /data-web-authn="checking"/, "SSR browser capability pending");
        for (const action of [
          "qa-register",
          "qa-login",
          "qa-request-code",
          "qa-verify-code",
          "qa-logout",
        ]) {
          assert.ok(
            !html.includes(`data-testid="${action}"`),
            `${action} must wait for browser checks`,
          );
        }
        assert.ok(!html.includes(secret), "The private runtime secret must not be serialized");
      }
      capabilities = undefined;
      const unavailable = await request(pagePath);
      assert.equal(unavailable.status, 503, "An unavailable capability probe is not a 404");
      await unavailable.body?.cancel();

      const write = (origin) =>
        request(`${authPath}/logout`, {
          method: "POST",
          headers: { Origin: origin, Cookie: cookie, "Content-Type": "application/json" },
          body: "{}",
        });
      const denied = await write("https://wrong.example");
      assert.equal(denied.status, 403);
      assert.deepEqual(await denied.json(), { error: { code: "invalid_request" } });
      const forwarded = await write(portalOrigin);
      assert.equal(forwarded.status, 204);
      assert.equal(forwarded.headers.get("cache-control"), "no-store");
      assert.deepEqual(forwarded.headers.getSetCookie(), [cookieHeader]);
      const logout = requests.at(-1);
      assert.equal(logout.method, "POST");
      assert.equal(logout.body, "{}");
      assert.equal(logout.headers.origin, portalOrigin);
      assert.equal(logout.headers.cookie, cookie);
      assert.equal(logout.headers["x-xca-proxy-secret"], secret);
      const actor = "bc9f17de-3023-49bd-9306-1d1377848613";
      const path = `/api/v1/admin/invitations/${actor}`;
      const body = JSON.stringify({ reason: "Nitro contract test" });
      const refusal = await request(path, {
        method: "DELETE",
        headers: {
          Origin: portalOrigin,
          Cookie: cookie,
          "Content-Type": "application/json",
          "X-XCA-Expected-User": actor,
        },
        body,
      });
      assert.equal(refusal.status, 403);
      assert.equal(refusal.headers.get("cache-control"), "no-store");
      assert.equal(refusal.headers.get("referrer-policy"), "no-referrer");
      const attempt = requests.at(-1);
      assert.equal(attempt.method, "DELETE");
      assert.equal(attempt.path, path);
      assert.equal(attempt.body, body);
      assert.equal(attempt.headers["x-xca-expected-user"], actor);
      assert.equal(attempt.headers.origin, portalOrigin);
      assert.equal(attempt.headers.cookie, cookie);
    },
  );
} finally {
  upstream.close();
  await once(upstream, "close");
}
console.log(
  "Nitro artifact: localized MDC SSR, CSS, proxy, session cookie and Passkey switch matrix verified",
);
