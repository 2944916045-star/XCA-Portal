import { expect, test } from "bun:test";
import type { PasskeyAssertionCredential, PasskeyBrowser } from "../auth/passkey/browser";
import { createAuthClient } from "../auth/session/client";
import type { Fetcher } from "../auth/session/http";
import { MemberChange } from "./member-change";
import { captureMemberIntent, type MemberDraft, type MemberIntent } from "./member-intent";
import {
  type Department,
  type MemberSummary,
  memberDetail,
  memberPage,
  membersPath,
} from "./member-records";

const actor = "92000000-0000-4000-8000-000000000001";
const member = "92000000-0000-4000-8000-000000000002";
const other = "92000000-0000-4000-8000-000000000003";
const path = `${membersPath}/${member}`;
const proof = "A".repeat(43);
const publicKey = { challenge: "YWJj", rpId: "localhost", userVerification: "required" };
const assertion: PasskeyAssertionCredential = {
  type: "public-key",
  id: "YWJj",
  rawId: "YWJj",
  response: { authenticatorData: "YQ", clientDataJSON: "Yg", signature: "Yw" },
};
const summary: MemberSummary = {
  user_id: member,
  login_name: "fixture",
  display_name: "Directory fixture",
  account_status: "active",
  membership_status: "active",
  joined_at: "2026-10-01T00:00:00Z",
  department_slugs: ["ai"],
  version: 7,
};
const draft = { kind: "status", status: "suspended" } as const;

function review(row: MemberSummary = summary, input: MemberDraft = draft): MemberIntent {
  const intent = captureMemberIntent(actor, row, input, "  Decision approved  ");
  if (!intent) throw new Error("Expected an eligible member change");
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
    switchCookie: () => {
      cookie = other;
    },
  };
}

const browser: Pick<PasskeyBrowser, "supported" | "get"> = {
  supported: () => true,
  get: async () => ({ ok: true, value: assertion }),
};

test("directory reads cannot expose undeclared account fields or another selection's history", () => {
  const detail = { ...summary, status_history: [], department_history: [] };
  expect(memberDetail(detail, other)).toBeUndefined();
  expect(memberDetail({ ...detail, authentication_method: "unknown" }, member)).toBeUndefined();
  expect(
    memberPage({ members: [{ ...summary, email: "hidden@example.invalid" }], next_cursor: null }),
  ).toBeUndefined();
  const none = {
    ...summary,
    membership_status: "none",
    joined_at: null,
    version: 0,
    department_slugs: [],
  };
  expect(memberPage({ members: [none], next_cursor: null })?.members[0]?.membership_status).toBe(
    "none",
  );
});

test("preparing a review excludes self changes, skipped transitions, and department additions while suspended", () => {
  expect(captureMemberIntent(actor, { ...summary, user_id: actor }, draft, "why")).toBeUndefined();
  for (const reason of [
    "staff@example.invalid",
    "OTP 123456",
    `#invite=${proof}`,
    "Cookie: test",
  ]) {
    expect(captureMemberIntent(actor, summary, draft, reason)).toBeUndefined();
  }
  expect(
    captureMemberIntent(
      actor,
      { ...summary, membership_status: "none", version: 0 },
      { kind: "status", status: "active" },
      "why",
    ),
  ).toBeUndefined();
  const suspended: MemberSummary = { ...summary, membership_status: "suspended" };
  expect(
    captureMemberIntent(
      actor,
      suspended,
      { kind: "departments", departments: ["ai", "events"] },
      "why",
    ),
  ).toBeUndefined();
  expect(
    captureMemberIntent(actor, suspended, { kind: "departments", departments: [] }, "  "),
  ).toBeUndefined();
  expect(
    captureMemberIntent(
      actor,
      suspended,
      { kind: "departments", departments: [] },
      "End assignment",
    ),
  ).toMatchObject({ previousDepartments: ["ai"], departments: [] });
});

test("a single review binds the same member, version, status and trimmed reason to all three Passkey requests", async () => {
  const { auth } = await session();
  const row = { ...summary };
  const intent = review(row);
  row.user_id = other;
  row.version++;
  const calls: { url: string; method?: string; body: unknown }[] = [];
  const request: Fetcher = async (url, init) => {
    calls.push({ url, method: init?.method, body: JSON.parse(String(init?.body)) });
    return url.endsWith("/options")
      ? Response.json({ flow_id: proof, publicKey })
      : new Response(null, { status: 204 });
  };
  const op = new MemberChange(intent, request, () => true, auth, browser);
  const first = op.submit();
  expect(await op.submit("email_otp")).toBe("alreadySubmitted");
  expect(await first).toBe("saved");
  const target = { version: 7, status: "suspended", reason: "Decision approved" };
  expect(calls).toEqual([
    { url: `${path}/step-up/options`, method: "POST", body: { target, method: "passkey" } },
    {
      url: `${path}/step-up/verify`,
      method: "POST",
      body: { target, flow_id: proof, credential: assertion },
    },
    { url: `${path}/status`, method: "PUT", body: { ...target, step_up_id: proof } },
  ]);
});

for (const cause of ["selection", "cookie", "cancel"] as const) {
  test(`a ${cause} change during the authenticator prompt cannot dispatch verify or PUT`, async () => {
    const { auth, switchCookie } = await session();
    const entered = Promise.withResolvers<void>();
    const release = Promise.withResolvers<void>();
    let selected = true;
    const calls: string[] = [];
    const op = new MemberChange(
      review(),
      async (url) => {
        calls.push(url);
        return Response.json({ flow_id: proof, publicKey });
      },
      () => selected,
      auth,
      {
        supported: () => true,
        get: async () => {
          entered.resolve();
          await release.promise;
          return { ok: true, value: assertion };
        },
      },
    );
    const result = op.submit();
    await entered.promise;
    if (cause === "cookie") switchCookie();
    if (cause === "selection") selected = false;
    if (cause === "cancel") op.cancel();
    release.resolve();
    expect(await result).toBe(cause === "cookie" ? "sessionChanged" : "cancelled");
    expect(calls).toEqual([`${path}/step-up/options`]);
  });
}

for (const [status, code, result] of [
  [401, "authentication_required", "signIn"],
  [403, "permission_denied", "denied"],
  [403, "recent_otp_required", "recentOtpRequired"],
  [409, "member_version_conflict", "conflict"],
] as const) {
  test(`the explicit recent OTP path stops on ${code}, without retrying or falling back`, async () => {
    const { auth } = await session();
    const calls: unknown[] = [];
    const op = new MemberChange(
      review(),
      async (url, init) => {
        calls.push({ url, method: JSON.parse(String(init?.body)).method });
        return Response.json({ error: { code } }, { status });
      },
      () => true,
      auth,
      browser,
    );
    expect(await op.submit("email_otp")).toBe(result);
    expect(calls).toEqual([{ url: `${path}/step-up/options`, method: "email_otp" }]);
  });
}

test("a lost department write uses the reviewed set once and reports an unknown outcome", async () => {
  const { auth } = await session();
  const selection: Department[] = ["events", "hardware"];
  const intent = review(summary, { kind: "departments", departments: selection });
  selection.pop();
  const writes: unknown[] = [];
  const op = new MemberChange(
    intent,
    async (url, init) => {
      writes.push({ url, method: init?.method, body: JSON.parse(String(init?.body)) });
      throw new TypeError("response interrupted");
    },
    () => true,
    auth,
    browser,
  );
  expect(await op.submit()).toBe("uncertain");
  expect(await op.submit()).toBe("alreadySubmitted");
  expect(writes).toEqual([
    {
      url: `${path}/departments`,
      method: "PUT",
      body: { version: 7, departments: ["events", "hardware"], reason: "Decision approved" },
    },
  ]);
});
