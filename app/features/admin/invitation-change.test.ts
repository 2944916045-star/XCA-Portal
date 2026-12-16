import { expect, test } from "bun:test";
import type { PasskeyAssertionCredential, PasskeyBrowser } from "../auth/passkey/browser";
import { createAuthClient } from "../auth/session/client";
import type { Fetcher } from "../auth/session/http";
import { PermissionController } from "../authorization/controller";
import { InvitationChange } from "./invitation-change";
import { captureBatch, captureCreation, captureRevocation } from "./invitation-intent";
import type { InvitationPreset } from "./invitation-preset";
import { type Invitation, invitationsPath } from "./invitation-records";

const actor = "93000000-0000-4000-8000-000000000001";
const id = "93000000-0000-4000-8000-000000000002";
const proof = "A".repeat(43);
const token = "Q".repeat(43);
const publicKey = { challenge: "YWJj", rpId: "localhost", userVerification: "required" };
const assertion: PasskeyAssertionCredential = {
  type: "public-key",
  id: "YWJj",
  rawId: "YWJj",
  response: { authenticatorData: "YQ", clientDataJSON: "Yg", signature: "Yw" },
};
const browser: Pick<PasskeyBrowser, "supported" | "get"> = {
  supported: () => true,
  get: async () => ({ ok: true, value: assertion }),
};
const invitation: Invitation = {
  id,
  login_name: "candidate",
  masked_email: "a…@example.invalid",
  account_type: "member",
  department_slugs: ["ai", "hardware"],
  roles: [],
  status: "active",
  created_at: "2026-09-01T00:00:00Z",
  expires_at: "2026-09-08T00:00:00Z",
  used_at: null,
  user_id: null,
  revoked_at: null,
  creator_id: actor,
  operator: null,
  reason: "Approved",
};
function createIntent(role_preset: InvitationPreset["role_preset"] = "none") {
  const intent = captureCreation(actor, {
    email: " A.B@example.invalid ",
    login: "Candidate",
    display: " Candidate ",
    preset: { account_type: "member", department_slugs: ["hardware", "ai"], role_preset },
    ttl: "168",
    unit: "hours",
    reason: " Approved ",
  });
  if (!intent) throw new Error("Expected a valid invitation");
  return intent;
}
async function session() {
  let cookie = actor;
  const auth = createAuthClient({
    fetch: async () =>
      Response.json({ identity: { user_id: cookie, user: "operator", label: "Operator" } }),
  });
  await auth.getSession();
  return {
    auth,
    switchUser: () => {
      cookie = id;
    },
  };
}

test("Passkey binds the reviewed target through verification and a single creation", async () => {
  const { auth } = await session();
  const calls: unknown[] = [];
  const request: Fetcher = async (path, init) => {
    calls.push([path, init?.method, JSON.parse(String(init?.body)), init?.cache]);
    if (path.endsWith("/options")) return Response.json({ flow_id: proof, publicKey });
    if (path.endsWith("/verify")) return new Response(null, { status: 204 });
    return Response.json({ invitation, token }, { status: 201 });
  };
  const intent = createIntent();
  const op = new InvitationChange(intent, request, () => true, auth, browser);
  const result = op.submit();
  expect(await op.submit("email_otp")).toBe("alreadySubmitted");
  expect(await result).toEqual({ invitation, token });
  const target = {
    email: "a.b@example.invalid",
    login_name: "candidate",
    display_name: "Candidate",
    account_type: "member",
    department_slugs: ["ai", "hardware"],
    role_preset: "none",
    ttl_us: 604800000000,
    reason: "Approved",
    request_id: intent.target.request_id,
  };
  expect(calls).toEqual([
    [`${invitationsPath}/step-up/options`, "POST", { method: "passkey", target }, "no-store"],
    [
      `${invitationsPath}/step-up/verify`,
      "POST",
      { flow_id: proof, credential: assertion, target },
      "no-store",
    ],
    [invitationsPath, "POST", { ...target, step_up_id: proof }, "no-store"],
  ]);
});

for (const order of ["focus first", "submission first"] as const) {
  test(`Passkey return keeps the invitation visible and submits once: ${order}`, async () => {
    const scope = { type: "global" } as const;
    const release = Promise.withResolvers<void>();
    const checking = Promise.withResolvers<void>();
    let returning = false;
    let reads = 0;
    let foreground: Promise<void> | undefined;
    const auth = createAuthClient({
      fetch: async () => {
        if (returning) {
          if (++reads === (order === "focus first" ? 2 : 1)) checking.resolve();
          await release.promise;
        }
        return Response.json({ identity: { user_id: actor, user: "operator", label: "Operator" } });
      },
    });
    await auth.getSession();
    const permissions = new PermissionController(
      auth,
      () => actor,
      async () => ({
        status: "ready",
        value: {
          user_id: actor,
          roles: [{ role: "membership_admin", scope }],
          permissions: ["invitation.read", "invitation.create"],
        },
      }),
    );
    permissions.start();
    await permissions.refresh();
    const current = () => permissions.can("invitation.create", scope);
    const calls: string[] = [];
    const op = new InvitationChange(
      createIntent(),
      async (path) => {
        calls.push(path);
        if (path.endsWith("/options")) return Response.json({ flow_id: proof, publicKey });
        if (path.endsWith("/verify")) return new Response(null, { status: 204 });
        return Response.json({ invitation, token }, { status: 201 });
      },
      current,
      auth,
      {
        ...browser,
        get: async () => {
          if (order === "focus first") foreground = permissions.foreground();
          returning = true;
          return { ok: true, value: assertion };
        },
      },
    );
    try {
      const result = op.submit();
      await checking.promise;
      if (order === "submission first") foreground = permissions.foreground();
      release.resolve();
      await foreground;
      expect(await result).toEqual({ invitation, token });
      expect(current()).toBe(true);
      expect(calls).toEqual([
        `${invitationsPath}/step-up/options`,
        `${invitationsPath}/step-up/verify`,
        invitationsPath,
      ]);
    } finally {
      permissions.dispose();
    }
  });
}

function batchIntent(role_preset: InvitationPreset["role_preset"] = "none") {
  const intent = captureBatch(
    actor,
    {
      email: "",
      login: "",
      display: "",
      reason: "Approved",
      ttl: "7",
      unit: "days",
      preset: { account_type: "member", department_slugs: ["hardware", "ai"], role_preset: "none" },
    },
    role_preset === "none"
      ? "ab@example.invalid,candidate,First\n\nabc@example.invalid,second,Second"
      : [
          { email: "ab@example.invalid", login: "", display: "" },
          {
            email: "abc@example.invalid",
            login: "second",
            display: "Second",
            preset: { account_type: "member", department_slugs: ["hardware", "ai"], role_preset },
          },
        ],
  );
  if (!intent) throw new Error("Expected a valid batch");
  return intent;
}

const full: Invitation = {
  ...invitation,
  roles: ["access_admin", "activity_admin", "membership_admin"],
};

test("a full invitation, mixed batch or revocation cannot request a recent OTP proof", async () => {
  const { auth } = await session();
  const revoke = captureRevocation(actor, full, "Replace");
  if (!revoke) throw new Error("Expected a revocation");
  const calls: string[] = [];
  const request: Fetcher = async (url) => {
    calls.push(url);
    return Response.json({ step_up_id: proof });
  };
  for (const intent of [createIntent("full_admin"), batchIntent("full_admin"), revoke]) {
    const op = new InvitationChange(intent, request, () => true, auth, browser);
    expect(await op.submit("email_otp")).toBe("invalidChange");
    expect(await op.submit()).toBe("alreadySubmitted");
  }
  expect(calls).toEqual([]);
});

test("missing Passkey prompts registration without falling back to email or attempting a write", async () => {
  const { auth } = await session();
  const calls: unknown[] = [];
  const intent = createIntent("full_admin");
  const op = new InvitationChange(
    intent,
    async (url, init) => {
      calls.push([url, JSON.parse(String(init?.body))]);
      return Response.json({ error: { code: "passkey_required" } }, { status: 403 });
    },
    () => true,
    auth,
    browser,
  );
  expect(await op.submit()).toBe("passkeyUnavailable");
  expect(calls).toEqual([
    [`${invitationsPath}/step-up/options`, { method: "passkey", target: intent.target }],
  ]);
});

test("single and mixed Passkey invitations release links only for the exact approved roles", async () => {
  const { auth } = await session();
  for (const intent of [createIntent("full_admin"), batchIntent("full_admin")]) {
    for (const exact of [true, false]) {
      const calls: unknown[] = [];
      const approved: Invitation = {
        ...full,
        roles: exact ? full.roles : ["activity_admin", "membership_admin"],
      };
      const first = intent.kind === "batch" ? intent.target.recipients[0] : intent.target;
      if (!first) throw new Error("Expected a reviewed recipient");
      const data =
        intent.kind === "create"
          ? { invitation: approved, token }
          : [
              {
                invitation: { ...invitation, login_name: first.login_name },
                token,
              },
              {
                invitation: { ...approved, id: actor, login_name: "second" },
                token: "E".repeat(43),
              },
            ];
      const op = new InvitationChange(
        intent,
        async (url, init) => {
          calls.push(JSON.parse(String(init?.body)));
          if (url.endsWith("/options")) return Response.json({ flow_id: proof, publicKey });
          if (url.endsWith("/verify")) return new Response(null, { status: 204 });
          return Response.json(data, { status: 201 });
        },
        () => true,
        auth,
        browser,
      );
      const { target } = intent;
      expect(await op.submit()).toEqual(exact ? data : "uncertain");
      expect(calls).toEqual([
        { method: "passkey", target },
        { flow_id: proof, credential: assertion, target },
        intent.kind === "create" ? { ...target, step_up_id: proof } : { target, step_up_id: proof },
      ]);
    }
  }
});

test("one Passkey proof covers the entire batch and reports the original line on a conflict", async () => {
  const { auth } = await session();
  const intent = batchIntent();
  const calls: unknown[] = [];
  const op = new InvitationChange(
    intent,
    async (path, init) => {
      calls.push([path, JSON.parse(String(init?.body))]);
      if (path.endsWith("/options")) return Response.json({ flow_id: proof, publicKey });
      if (path.endsWith("/verify")) return new Response(null, { status: 204 });
      return Response.json(
        { error: { code: "invitation_conflict", position: 2 } },
        { status: 409 },
      );
    },
    () => true,
    auth,
    browser,
  );
  expect(await op.submit()).toBe("conflict");
  expect(op.conflictLine).toBe(3);
  expect(await op.submit()).toBe("alreadySubmitted");
  const { target } = intent;
  expect(calls).toEqual([
    [`${invitationsPath}/step-up/options`, { method: "passkey", target }],
    [`${invitationsPath}/step-up/verify`, { flow_id: proof, credential: assertion, target }],
    [`${invitationsPath}/batch`, { target, step_up_id: proof }],
  ]);
});

test("batch creation releases only complete, ordered results with independent IDs and tokens", async () => {
  const { auth } = await session();
  const first = { invitation, token };
  const second = {
    invitation: { ...invitation, id: actor, login_name: "second" },
    token: "E".repeat(43),
  };
  const valid = [first, second];
  for (const data of [
    valid,
    [first],
    [second, first],
    [first, { ...second, token }],
    [first, { ...second, invitation: { ...second.invitation, id } }],
    [first, { ...second, invitation: { ...second.invitation, department_slugs: ["ai"] } }],
    [first, { ...second, invitation: { ...second.invitation, roles: ["membership_admin"] } }],
    [
      first,
      {
        ...second,
        invitation: { ...second.invitation, account_type: "portal", department_slugs: [] },
      },
    ],
    null,
  ]) {
    let writes = 0;
    const op = new InvitationChange(
      batchIntent(),
      async (path) => {
        if (path.endsWith("/options")) return Response.json({ step_up_id: proof });
        writes++;
        if (!data) throw new TypeError("lost batch response");
        return Response.json(data, { status: 201 });
      },
      () => true,
      auth,
      browser,
    );
    expect(await op.submit("email_otp")).toEqual(data === valid ? valid : "uncertain");
    expect(await op.submit()).toBe("alreadySubmitted");
    expect(writes).toBe(1);
  }
});

test("explicit recent OTP revocation binds the exact invitation and never retries conflicts", async () => {
  const { auth } = await session();
  const intent = captureRevocation(actor, invitation, " Replaced ");
  if (!intent) throw new Error("Expected a revocable invitation");
  const calls: unknown[] = [];
  const op = new InvitationChange(
    intent,
    async (path, init) => {
      calls.push([path, init?.method, JSON.parse(String(init?.body))]);
      if (path.endsWith("/options")) return Response.json({ step_up_id: proof });
      return Response.json({ error: { code: "invitation_conflict" } }, { status: 409 });
    },
    () => true,
    auth,
    browser,
  );
  expect(await op.submit("email_otp")).toBe("conflict");
  expect(await op.submit()).toBe("alreadySubmitted");
  expect(calls).toEqual([
    [
      `${invitationsPath}/step-up/options`,
      "POST",
      { method: "email_otp", target: { invitation_id: id, reason: "Replaced" } },
    ],
    [`${invitationsPath}/${id}`, "DELETE", { reason: "Replaced", step_up_id: proof }],
  ]);
});

for (const cause of ["selection", "session", "cancel"] as const) {
  test(`${cause} change during Passkey stops before verification`, async () => {
    const { auth, switchUser } = await session();
    const calls: string[] = [];
    let current = true;
    const op = new InvitationChange(
      createIntent(),
      async (url) => {
        calls.push(url);
        return Response.json({ flow_id: proof, publicKey });
      },
      () => current,
      auth,
      {
        supported: () => true,
        get: async () => {
          if (cause === "session") switchUser();
          if (cause === "cancel") op.cancel();
          if (cause === "selection") current = false;
          return { ok: true, value: assertion };
        },
      },
    );
    expect(await op.submit()).toBe(cause === "session" ? "sessionChanged" : "cancelled");
    expect(calls).toEqual([`${invitationsPath}/step-up/options`]);
  });
}

for (const cause of [
  "lost",
  "wrongActor",
  "wrongAddress",
  "wrongLogin",
  "wrongType",
  "wrongDepartments",
  "wrongRoles",
  "invalidToken",
  "stale",
] as const) {
  test(`${cause} creation response never releases a secret or replays a write`, async () => {
    const { auth } = await session();
    let selected = true;
    const calls: string[] = [];
    const op = new InvitationChange(
      createIntent(),
      async (path) => {
        calls.push(path);
        if (path.endsWith("/options")) return Response.json({ step_up_id: proof });
        if (cause === "lost") throw new TypeError("interrupted");
        if (cause === "stale") selected = false;
        const item = { ...invitation };
        if (cause === "wrongActor") item.creator_id = id;
        if (cause === "wrongAddress") item.masked_email = "b…@example.invalid";
        if (cause === "wrongLogin") item.login_name = "other";
        if (cause === "wrongType") {
          item.account_type = "portal";
          item.department_slugs = [];
        }
        if (cause === "wrongDepartments") item.department_slugs = ["ai", "events"];
        if (cause === "wrongRoles") item.roles = ["membership_admin"];
        return Response.json(
          { invitation: item, token: cause === "invalidToken" ? "bad" : token },
          { status: 201 },
        );
      },
      () => selected,
      auth,
      browser,
    );
    expect(await op.submit("email_otp")).toBe("uncertain");
    expect(await op.submit()).toBe("alreadySubmitted");
    expect(calls).toEqual([`${invitationsPath}/step-up/options`, invitationsPath]);
  });
}
