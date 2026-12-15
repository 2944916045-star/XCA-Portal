import { expect, test } from "bun:test";
import { roleIntent } from "../admin/role-change";
import type { PasskeyAssertionCredential, PasskeyBrowser } from "../auth/passkey/browser";
import { createAuthClient } from "../auth/session/client";
import type { Fetcher } from "../auth/session/http";
import { PERMISSIONS_CHANGED, permissionEvents } from "../auth/session/tab-sync";
import { RoleAssignmentWorkflow } from "./assignments";
import type { RoleBundle } from "./role-presets";

const actor = "24000000-0000-4000-8000-000000000001";
const member = "24000000-0000-4000-8000-000000000002";
const other = "24000000-0000-4000-8000-000000000003";
const id = "24000000-0000-4000-8000-000000000004";
const proof = "A".repeat(43);
const assignments = "/api/v1/rbac/assignments";
const options = "/api/v1/rbac/step-up/options";
const verify = "/api/v1/rbac/step-up/verify";
const publicKey = { challenge: "YWJj", rpId: "localhost", userVerification: "required" };
const assertion: PasskeyAssertionCredential = {
  type: "public-key",
  id: "YWJj",
  rawId: "YWJj",
  response: { clientDataJSON: "YQ", authenticatorData: "Yg", signature: "Yw", userHandle: "ZA" },
};
const grant = { action: "grant", userId: member, reason: "member appointment" } as const;
const revoke = {
  action: "revoke",
  assignmentId: id,
  userId: member,
  reason: "term ended",
} as const;
const active = {
  user_id: member,
  role: "membership_admin",
  scope: { type: "global" },
  id,
  granted_by: actor,
  grant_source: "web",
  grant_reason: grant.reason,
  revoked_at: null,
};
const activity = { ...active, role: "activity_admin", id: "24000000-0000-4000-8000-000000000005" };
const access = { ...active, role: "access_admin", id: "24000000-0000-4000-8000-000000000006" };
const bundlePath = `${assignments}/bundle`;

function bundleRequest(preset: RoleBundle) {
  return roleIntent(
    { action: "grant", userId: member, preset, login: "candidate", name: "Member" },
    grant.reason,
  );
}

const revoked = {
  ...active,
  revoked_at: "2026-12-10T00:00:00Z",
  revoked_by: actor,
  revoke_source: "web",
  revoke_reason: revoke.reason,
};

interface Call {
  path: string;
  method?: string;
  body?: unknown;
}

async function fixture(
  responses: (call: Call) => Response | Promise<Response>,
  assertionPrompt: PasskeyBrowser["get"] = async () => ({ ok: true, value: assertion }),
) {
  let cookie: string | null = actor;
  const auth = createAuthClient({
    fetch: async () =>
      Response.json({
        identity: cookie && { user_id: cookie, user: "operator", label: "Operator" },
      }),
  });
  await auth.getSession();
  const calls: Call[] = [];
  const fetcher: Fetcher = async (path, init) => {
    expect(new Headers(init?.headers).get("X-XCA-Expected-User")).toBe(actor);
    expect(init?.redirect).toBe("error");
    const call = { path, method: init?.method, body: init?.body && JSON.parse(String(init.body)) };
    calls.push(call);
    return responses(call);
  };
  const flow = new RoleAssignmentWorkflow(auth, fetcher, {
    supported: () => true,
    get: assertionPrompt,
  });
  return {
    auth,
    flow,
    calls,
    setCookie(value: string | null) {
      cookie = value;
    },
  };
}

function granted(call: Call) {
  if (call.path === options) return Response.json({ flow_id: proof, publicKey });
  if (call.path === verify) return new Response(null, { status: 204 });
  if (call.path === assignments) return Response.json(active, { status: 201 });
  throw new Error("Unexpected API operation");
}

function pausePrompt() {
  const entered = Promise.withResolvers<void>();
  const release = Promise.withResolvers<void>();
  const get: PasskeyBrowser["get"] = async () => {
    entered.resolve();
    await release.promise;
    return { ok: true, value: assertion };
  };
  return { entered: entered.promise, release: release.resolve, get };
}

test("a one-shot grant binds its captured target to the Passkey ceremony and role change", async () => {
  const h = await fixture(granted);
  const draft = { ...grant, userId: member, reason: grant.reason as string };
  const operation = h.flow.prepare(draft);
  draft.userId = other;
  draft.reason = "new selection";
  const submitted = operation.submit();
  expect(await operation.submit()).toEqual({ status: "rejected", code: "already_submitted" });
  expect(await submitted).toEqual({ status: "applied", assignmentId: id });
  expect(await operation.submit()).toEqual({ status: "rejected", code: "already_submitted" });
  const target = { user_id: member, role: "membership_admin", scope: "global" };
  expect(h.calls).toEqual([
    { path: options, method: "POST", body: { method: "passkey", purpose: "rbac_grant", target } },
    {
      path: verify,
      method: "POST",
      body: { flow_id: proof, purpose: "rbac_grant", target, credential: assertion },
    },
    {
      path: assignments,
      method: "POST",
      body: { ...target, reason: grant.reason, step_up_id: proof },
    },
  ]);
});

test("tampered role selections cannot request direct access, unknown bundles or mixed grants", async () => {
  const h = await fixture(granted);
  for (const fields of [
    { role: "access_admin" },
    { bundle: "access_admin" },
    { role: "membership_admin", bundle: "full_admin" },
    { bundle: null },
  ]) {
    const request = { ...grant };
    Object.assign(request, fields);
    expect(await h.flow.prepare(request).submit()).toEqual({
      status: "rejected",
      code: "invalid_request",
    });
  }
  expect(h.calls).toEqual([]);
});

test("global access binds the complete selection to one Passkey assertion and a single bundle write", async () => {
  const h = await fixture((call) =>
    call.path === bundlePath
      ? Response.json({ assignments: [activity, access] }, { status: 201 })
      : granted(call),
  );
  const request = bundleRequest("full_admin");
  const operation = h.flow.prepare(request);
  expect(await operation.submit()).toEqual({
    status: "applied",
    assignmentIds: [activity.id, access.id],
  });
  const target = { user_id: member, bundle: "full_admin", scope: "global" };
  expect(h.calls).toEqual([
    { path: options, method: "POST", body: { method: "passkey", purpose: "rbac_bundle", target } },
    {
      path: verify,
      method: "POST",
      body: { flow_id: proof, purpose: "rbac_bundle", target, credential: assertion },
    },
    {
      path: bundlePath,
      method: "POST",
      body: { ...target, reason: grant.reason, step_up_id: proof },
    },
  ]);
});

test("global grants reject OTP before options and surface a missing Passkey without fallback", async () => {
  const h = await fixture(() =>
    Response.json({ error: { code: "passkey_required" } }, { status: 403 }),
  );
  const request = bundleRequest("full_admin");
  expect(await h.flow.prepare(request).submit("email_otp")).toEqual({
    status: "rejected",
    code: "invalid_request",
  });
  expect(h.calls).toEqual([]);
  expect(await h.flow.prepare(request).submit()).toEqual({
    status: "rejected",
    code: "passkey_required",
  });
  expect(h.calls.map(({ path }) => path)).toEqual([options]);
});

test("operations grants accept a recent OTP and distinguish a concurrent no-op from new roles", async () => {
  for (const rows of [[active, activity], []]) {
    const h = await fixture(({ path }) =>
      path === options
        ? Response.json({ step_up_id: proof })
        : Response.json({ assignments: rows }, { status: 201 }),
    );
    expect(await h.flow.prepare(bundleRequest("operations_admin")).submit("email_otp")).toEqual({
      status: "applied",
      assignmentIds: rows.map((row) => row.id),
    });
    const target = { user_id: member, bundle: "operations_admin", scope: "global" };
    expect(h.calls).toEqual([
      {
        path: options,
        method: "POST",
        body: { method: "email_otp", purpose: "rbac_bundle", target },
      },
      {
        path: bundlePath,
        method: "POST",
        body: { ...target, reason: grant.reason, step_up_id: proof },
      },
    ]);
  }
});

test("bundle confirmation rejects other roles, duplicate grants and actor or account substitutions", async () => {
  for (const rows of [
    [access],
    [active, { ...active, id: activity.id }],
    [active, { ...activity, id }],
    [{ ...active, granted_by: other }],
    [{ ...active, user_id: other }],
    [{ ...active, grant_reason: "unrelated" }],
    [revoked],
  ]) {
    const h = await fixture((call) => {
      if (call.path === bundlePath) return Response.json({ assignments: rows }, { status: 201 });
      if (call.method === "GET") return Response.json({ assignments: [active], next_cursor: null });
      return granted(call);
    });
    expect(await h.flow.prepare(bundleRequest("operations_admin")).submit()).toEqual({
      status: "uncertain",
      observation: { state: "incomplete" },
    });
    expect(h.calls.map(({ path }) => path)).toEqual([
      options,
      verify,
      bundlePath,
      `${assignments}?user_id=${member}&active_only=true&limit=3`,
    ]);
  }
});

test("a lost global bundle response reads all roles together without claiming or retrying the grant", async () => {
  const h = await fixture((call) => {
    if (call.path === bundlePath) throw new TypeError("Response lost");
    if (call.method === "GET")
      return Response.json({ assignments: [access, active, activity], next_cursor: null });
    return granted(call);
  });
  expect(await h.flow.prepare(bundleRequest("full_admin")).submit()).toEqual({
    status: "uncertain",
    observation: { state: "complete" },
  });
  expect(h.calls.map(({ method }) => method)).toEqual(["POST", "POST", "POST", "GET"]);
});

test("recovery uses only the existing recent OTP and revokes the selected active assignment", async () => {
  const h = await fixture(({ path, method }) => {
    if (method === "GET") return Response.json({ assignments: [active], next_cursor: null });
    if (path === options) return Response.json({ step_up_id: proof });
    return Response.json(revoked);
  });
  expect(await h.flow.prepare(revoke).submit("email_otp")).toEqual({
    status: "applied",
    assignmentId: id,
  });
  expect(h.calls).toEqual([
    {
      path: `${assignments}?user_id=${member}&role=membership_admin&active_only=true&limit=1`,
      method: "GET",
      body: undefined,
    },
    {
      path: options,
      method: "POST",
      body: { purpose: "rbac_revoke", target: { assignment_id: id }, method: "email_otp" },
    },
    {
      path: `${assignments}/${id}`,
      method: "DELETE",
      body: { reason: revoke.reason, step_up_id: proof },
    },
  ]);
});

for (const action of ["cancel", "retarget", "switch-cookie", "logout-login"] as const) {
  test(`${action} during the browser prompt discards the assertion without submission`, async () => {
    const prompt = pausePrompt();
    const h = await fixture(granted, prompt.get);
    const operation = h.flow.prepare(grant);
    const running = operation.submit();
    await prompt.entered;
    if (action === "cancel") operation.cancel();
    if (action === "retarget") h.flow.prepare({ ...grant, userId: other }).cancel();
    if (action === "switch-cookie") h.setCookie(other);
    if (action === "logout-login") {
      h.setCookie(null);
      await h.auth.getSession();
      h.setCookie(actor);
      await h.auth.getSession();
    }
    prompt.release();
    expect(await running).toEqual({
      status: "rejected",
      code: action === "cancel" || action === "retarget" ? "cancelled" : "session_changed",
    });
    expect(h.calls.map((item) => item.path)).toEqual([options]);
  });
}

test("a known stale cookie and unavailable write coordination both stop before options", async () => {
  const h = await fixture(granted);
  const operation = h.flow.prepare(grant);
  h.setCookie(other);
  expect(await operation.submit()).toEqual({ status: "rejected", code: "session_changed" });
  expect(h.calls).toEqual([]);
  const blocked = new RoleAssignmentWorkflow(
    {
      getSnapshot: () => h.auth.getSnapshot(),
      getSession: () => h.auth.getSession(),
      subscribe: (listener) => h.auth.subscribe(listener),
      coordinateSensitive: async () => ({ ok: false, code: "write_coordination_unavailable" }),
    },
    async () => {
      throw new Error("Unavailable coordination must stop before options");
    },
  );
  expect(await blocked.prepare(grant).submit("email_otp")).toEqual({
    status: "rejected",
    code: "write_coordination_unavailable",
  });
});

for (const [status, code] of [
  [400, "invalid_or_expired_step_up"],
  [403, "permission_denied"],
  [409, "assignment_conflict"],
] as const) {
  test(`a definitive role rejection (${code}) is not replayed or reported as successful`, async () => {
    const h = await fixture((call) =>
      call.path === assignments ? Response.json({ error: { code } }, { status }) : granted(call),
    );
    let invalidations = 0;
    const notified = () => {
      invalidations++;
    };
    permissionEvents.addEventListener(PERMISSIONS_CHANGED, notified);
    try {
      expect(await h.flow.prepare(grant).submit()).toEqual({ status: "rejected", code });
      expect(h.calls.map(({ path }) => path)).toEqual([options, verify, assignments]);
      expect(invalidations).toBe(code === "permission_denied" ? 1 : 0);
    } finally {
      permissionEvents.removeEventListener(PERMISSIONS_CHANGED, notified);
    }
  });
}

test("Passkey failure never silently requests an OTP proof or sends a new code", async () => {
  const h = await fixture(() =>
    Response.json({ error: { code: "recent_otp_required" } }, { status: 403 }),
  );
  expect(await h.flow.prepare(grant).submit()).toEqual({
    status: "rejected",
    code: "recent_otp_required",
  });
  expect(h.calls.map(({ path }) => path)).toEqual([options]);
});

for (const loss of ["network", "abort", "switch-cookie"] as const) {
  test(`a dispatched grant with ${loss} is reconciled by reading, never by reissuing`, async () => {
    const entered = Promise.withResolvers<void>();
    const write = Promise.withResolvers<Response>();
    const h = await fixture((call) => {
      if (call.path === assignments) {
        entered.resolve();
        return write.promise;
      }
      if (call.method === "GET") return Response.json({ assignments: [active], next_cursor: null });
      return granted(call);
    });
    const operation = h.flow.prepare(grant);
    const running = operation.submit();
    await entered.promise;
    expect(await h.flow.prepare(grant).submit()).toEqual({ status: "rejected", code: "busy" });
    if (loss === "abort") operation.cancel();
    if (loss === "switch-cookie") h.setCookie(other);
    write.reject(new TypeError("Response unavailable"));
    expect(await running).toEqual({
      status: "uncertain",
      observation:
        loss === "switch-cookie" ? { state: "unknown" } : { state: "active", assignmentId: id },
    });
    expect(h.calls.map((c) => c.method)).toEqual(
      loss === "switch-cookie" ? ["POST", "POST", "POST"] : ["POST", "POST", "POST", "GET"],
    );
    expect(await operation.submit()).toEqual({ status: "rejected", code: "already_submitted" });
  });
}

test("an ambiguous revoke reads the selected account's history with the same filter on each page", async () => {
  const cursor = "24000000-0000-4000-8000-000000000005";
  const h = await fixture(({ path, method }) => {
    if (path === options) return Response.json({ step_up_id: proof });
    if (method === "DELETE") return new Response(null, { status: 503 });
    const query = new URL(path, "http://localhost").searchParams;
    if (query.get("active_only") === "true")
      return Response.json({ assignments: [active], next_cursor: null });
    if (query.has("cursor")) return Response.json({ assignments: [revoked], next_cursor: null });
    return Response.json({ assignments: [{ ...active, id: cursor }], next_cursor: cursor });
  });
  expect(await h.flow.prepare(revoke).submit("email_otp")).toEqual({
    status: "uncertain",
    observation: { state: "revoked", assignmentId: id },
  });
  const history = `${assignments}?user_id=${member}&role=membership_admin&active_only=false&limit=100`;
  expect(h.calls.slice(3).map(({ method, path }) => [method, path])).toEqual([
    ["GET", history],
    ["GET", `${history}&cursor=${cursor}`],
  ]);
});

test("a revoked assignment-read permission stops before a recovery proof is requested", async () => {
  const h = await fixture(() =>
    Response.json({ error: { code: "permission_denied" } }, { status: 403 }),
  );
  expect(await h.flow.prepare(revoke).submit("email_otp")).toEqual({
    status: "rejected",
    code: "permission_denied",
  });
  expect(h.calls.map(({ method }) => method)).toEqual(["GET"]);
});

test("a malformed success cannot substitute another actor's role change for this one", async () => {
  const h = await fixture((call) => {
    if (call.path === assignments)
      return Response.json({ ...active, granted_by: other }, { status: 201 });
    if (call.method === "GET")
      return Response.json({ assignments: [{ ...active, user_id: other }], next_cursor: null });
    return granted(call);
  });
  let notifications = 0;
  const notified = () => {
    notifications++;
  };
  permissionEvents.addEventListener(PERMISSIONS_CHANGED, notified);
  try {
    expect(await h.flow.prepare(grant).submit()).toEqual({
      status: "uncertain",
      observation: { state: "unknown" },
    });
    expect(notifications).toBe(1);
  } finally {
    permissionEvents.removeEventListener(PERMISSIONS_CHANGED, notified);
  }
});
