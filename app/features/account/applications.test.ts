import { expect, test } from "bun:test";
import { ref } from "vue";
import { createAuthClient } from "../auth/session/client";
import type { AuthorizedApp } from "./applications";
import { ApplicationsController } from "./use-applications";

const member = "70000000-0000-4000-8000-000000000001";
const other = "70000000-0000-4000-8000-000000000002";
const app: AuthorizedApp = {
  client_id: "notes",
  name: "Notes",
  description: "Private notebook",
  scopes: ["openid", "profile"],
  granted_at: "2026-01-02T03:04:05.123456Z",
  sessions: 2,
};
const calendar: AuthorizedApp = {
  ...app,
  client_id: "calendar",
  name: "Calendar",
  scopes: ["openid", "email"],
  sessions: 0,
};
const list = (items: unknown[], userId = member) =>
  Response.json({ user_id: userId, applications: items });

type Reply = (method: string | undefined) => Response | Promise<Response>;

async function fixture() {
  let user: string | null = member;
  const auth = createAuthClient({
    fetch: async () =>
      Response.json({ identity: user && { user_id: user, user: "member", label: "Member" } }),
  });
  await auth.getSession();
  const requests: (RequestInit & { path: string })[] = [];
  let respond: Reply = () => list([app, calendar]);
  const controller = new ApplicationsController(auth, ref(true), async (path, init) => {
    requests.push({ path, ...init });
    return respond(init?.method);
  });
  function first() {
    const state = controller.state.value;
    if (state.status !== "ready" || !state.items[0]) throw new Error("Missing authorized app");
    return state.items[0];
  }
  return {
    auth,
    controller,
    requests,
    first,
    setUser(value: string | null) {
      user = value;
    },
    replyWith(next: Reply) {
      respond = next;
    },
  };
}

test("only the expected account's unique, valid grants are available for review", async () => {
  const h = await fixture();
  const { controller } = h;
  h.replyWith(() => list([{ ...app, extra_private_field: "ignored" }, calendar]));
  await controller.start(member);
  expect(controller.state.value).toEqual({ status: "ready", items: [app, calendar] });
  h.replyWith(() => list([calendar], other));
  await controller.refresh();
  expect(controller.state.value).toEqual({ status: "unavailable" });
  for (const invalid of [
    { client_id: "" },
    { client_id: app.client_id },
    { scopes: ["openid", "profile", "profile"] },
    { scopes: ["openid", "admin"] },
    { scopes: ["email"] },
    { granted_at: "not a date" },
    { granted_at: "2026" },
    { sessions: -1 },
    { sessions: 0.5 },
  ]) {
    h.replyWith(() => list([app, { ...calendar, ...invalid }]));
    await controller.refresh();
    expect(controller.state.value).toEqual({ status: "unavailable" });
  }
  controller.stop();
});

test("a disabled or unavailable provider never looks like an empty inventory", async () => {
  const h = await fixture();
  h.replyWith(() => new Response(null, { status: 404 }));
  await h.controller.start(member);
  expect(h.controller.state.value.status).toBe("disabled");
  h.replyWith(() => new Response(null, { status: 503 }));
  await h.controller.refresh();
  expect(h.controller.state.value.status).toBe("unavailable");
  h.replyWith(() => list([]));
  await h.controller.refresh();
  expect(h.controller.state.value).toEqual({ status: "ready", items: [] });
  h.controller.stop();
});

test("revocation consumes one confirmation, binds both requests and reloads the surviving grants", async () => {
  const h = await fixture();
  const { controller, requests } = h;
  await controller.start(member);
  const stale = h.first();
  controller.select(stale);
  await controller.refresh();
  expect(controller.target.value).toBeUndefined();
  controller.select(stale);
  await controller.confirm();
  expect(requests.map((req) => req.method)).toEqual(["GET", "GET"]);
  const pending = Promise.withResolvers<Response>();
  const entered = Promise.withResolvers<void>();
  h.replyWith((method) => {
    if (method === "GET") return list([calendar]);
    entered.resolve();
    return pending.promise;
  });
  controller.select(h.first());
  const saving = controller.confirm();
  await entered.promise;
  expect(controller.revoking.value).toBe(true);
  await controller.confirm();
  await controller.refresh();
  pending.resolve(new Response(null, { status: 204 }));
  await saving;
  expect(requests.map((req) => req.method)).toEqual(["GET", "GET", "POST", "GET"]);
  for (const request of requests) {
    expect(request.path).toBe("/api/v1/oidc/applications");
    expect(new Headers(request.headers).get("X-XCA-Expected-User")).toBe(member);
    expect(request.cache).toBe("no-store");
    expect(request.credentials).toBe("same-origin");
    expect(request.redirect).toBe("error");
  }
  expect(requests[2]?.body).toBe(JSON.stringify({ client_id: app.client_id }));
  expect(controller.state.value).toEqual({ status: "ready", items: [calendar] });
  expect(controller.notice.value).toBe("revoked");
  controller.stop();
});

test("an interrupted revocation reconciles without claiming success or replaying the request", async () => {
  const h = await fixture();
  await h.controller.start(member);
  h.replyWith((method) => {
    if (method === "POST") throw new TypeError("Lost response");
    return list([calendar]);
  });
  h.controller.select(h.first());
  await h.controller.confirm();
  expect(h.controller.notice.value).toBe("uncertain");
  expect(h.controller.state.value).toEqual({ status: "ready", items: [calendar] });
  await h.controller.refresh();
  await h.controller.confirm();
  expect(h.requests.map((req) => req.method)).toEqual(["GET", "POST", "GET", "GET"]);
  h.controller.stop();
});

test("a foreground refresh keeps an open confirmation only for the same grant", async () => {
  const h = await fixture();
  await h.controller.start(member);
  h.controller.select(h.first());
  await h.controller.foreground();
  expect(h.controller.target.value).toBe(h.first());
  h.replyWith(() => list([{ ...app, granted_at: "2026-06-01T00:00:00Z" }]));
  await h.controller.foreground();
  expect(h.controller.target.value).toBeUndefined();
  await h.controller.confirm();
  expect(h.requests.map((request) => request.method)).toEqual(["GET", "GET", "GET"]);
  h.controller.stop();
});

test("a cookie switch before confirmation cannot send the old account's choice", async () => {
  const h = await fixture();
  await h.controller.start(member);
  h.controller.select(h.first());
  h.setUser(other);
  await h.controller.confirm();
  expect(h.requests.map((req) => req.method)).toEqual(["GET"]);
  expect(h.controller.state.value).toEqual({ status: "unavailable" });
  expect(h.controller.target.value).toBeUndefined();
  expect(h.controller.notice.value).toBeUndefined();
  h.replyWith(() => list([calendar], other));
  await h.controller.start(other);
  expect(new Headers(h.requests.at(-1)?.headers).get("X-XCA-Expected-User")).toBe(other);
  expect(h.controller.state.value).toEqual({ status: "ready", items: [calendar] });
  h.controller.stop();
});

test("a late response after switching accounts or returning from history cannot restore private data", async () => {
  const h = await fixture();
  const pending = Promise.withResolvers<Response>();
  h.replyWith(() => pending.promise);
  const old = h.controller.start(member);
  h.setUser(other);
  await h.auth.getSession();
  expect(h.requests[0]?.signal?.aborted).toBe(true);
  h.replyWith(() => list([calendar], other));
  await h.controller.start(other);
  pending.resolve(list([app]));
  await old;
  expect(h.controller.state.value).toEqual({ status: "ready", items: [calendar] });
  h.controller.select(h.first());
  h.controller.stop();
  h.setUser(null);
  await h.controller.start(other, true);
  await h.controller.confirm();
  expect(h.controller.state.value).toEqual({ status: "unavailable" });
  expect(h.controller.target.value).toBeUndefined();
  expect(h.requests.map((req) => req.method)).toEqual(["GET", "GET"]);
  h.controller.stop();
});

test("switching accounts during revocation discards the late result without refreshing the old subject", async () => {
  const h = await fixture();
  const pending = Promise.withResolvers<Response>();
  const entered = Promise.withResolvers<void>();
  await h.controller.start(member);
  h.replyWith(() => {
    entered.resolve();
    return pending.promise;
  });
  h.controller.select(h.first());
  const saving = h.controller.confirm();
  await entered.promise;
  h.setUser(other);
  await h.auth.getSession();
  h.replyWith(() => list([calendar], other));
  await h.controller.start(other);
  pending.resolve(new Response(null, { status: 204 }));
  await saving;
  expect(h.requests[1]?.signal?.aborted).toBe(true);
  expect(h.requests.map((req) => req.method)).toEqual(["GET", "POST", "GET"]);
  expect(h.controller.notice.value).toBeUndefined();
  expect(h.controller.state.value).toEqual({ status: "ready", items: [calendar] });
  h.controller.stop();
});

test("a denied write lock still permits reads but never dispatches the revocation", async () => {
  const h = await fixture();
  await h.controller.start(member);
  h.auth.coordinateSensitive = async () =>
    ({ ok: false, code: "write_coordination_unavailable" }) as const;
  h.controller.select(h.first());
  await h.controller.confirm();
  expect(h.controller.writesReady.value).toBe(false);
  h.controller.select(h.first());
  expect(h.controller.target.value).toBeUndefined();
  expect(h.requests.some((request) => request.method === "POST")).toBe(false);
  h.controller.stop();
});
