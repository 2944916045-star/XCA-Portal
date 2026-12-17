import { expect, test } from "bun:test";
import { initialSelection, invitationSearch } from "./invitation-filters";
import {
  batchLimit,
  captureBatch,
  captureCreation,
  captureRevocation,
  type InvitationDraft,
  invitationScope,
  parseRecipients,
} from "./invitation-intent";
import { type InvitationPreset, portalPreset, validPreset } from "./invitation-preset";
import {
  type Invitation,
  invitationDetail,
  invitationPage,
  recoveredInvitation,
} from "./invitation-records";

const actor = "93600000-0000-4000-8000-000000000001";
const id = "93600000-0000-4000-8000-000000000002";
const draft: InvitationDraft = {
  email: "  A.Test+Invite@Example.INVALID ",
  login: " Invited_Member-1 ",
  display: "  New member ",
  preset: portalPreset(),
  ttl: "168",
  unit: "hours",
  reason: "  Approved  ",
};

test("review binds normalized identifiers, Unicode display name, exact lifetime and a fresh request", () => {
  const first = captureCreation(actor, draft);
  expect(first?.target).toMatchObject({
    email: "a.test+invite@example.invalid",
    login_name: "invited_member-1",
    display_name: "New member",
    account_type: "portal",
    department_slugs: [],
    role_preset: "none",
    ttl_us: 604800000000,
    reason: "Approved",
  });
  expect(captureCreation(actor, draft)?.target.request_id).not.toBe(first?.target.request_id);
  for (const [ttl, unit, expected] of [
    ["1", "microseconds", 1],
    ["31536000000000", "microseconds", 31536000000000],
    ["365", "days", 31536000000000],
    ["8760", "hours", 31536000000000],
  ] as const) {
    expect(captureCreation(actor, { ...draft, ttl, unit })?.target.ttl_us).toBe(expected);
  }
});

test("a single review fills only missing names and never writes generated names into the draft", () => {
  const input = { ...draft, login: "", display: "  " };
  const first = captureCreation(actor, input);
  const second = captureCreation(actor, input);
  if (!first || !second) throw new Error("Expected two email-only reviews");
  expect(first.target.login_name).toMatch(/^user-[a-f0-9]{16}$/);
  expect(first.target.display_name).toBe(first.target.login_name);
  expect(Object.isFrozen(first.target)).toBe(true);
  expect(second.target.login_name).not.toBe(first.target.login_name);
  expect(input.login).toBe("");
  expect(input.display).toBe("  ");
  expect(captureCreation(actor, { ...draft, display: "" })?.target.display_name).toBe(
    "invited_member-1",
  );
  expect(captureCreation(actor, { ...draft, login: " \t " })?.target).toMatchObject({
    login_name: expect.stringMatching(/^user-[a-f0-9]{16}$/),
    display_name: "New member",
  });
});

test("membership approval is normalized, immutable and bound to a fresh single review", () => {
  const preset: InvitationPreset = {
    account_type: "member",
    department_slugs: ["networks", "ai", "hardware", "events"],
    role_preset: "none",
  };
  const first = captureCreation(actor, { ...draft, preset });
  expect(first?.target.department_slugs).toEqual(["ai", "events", "hardware", "networks"]);
  expect(Object.isFrozen(first?.target.department_slugs)).toBe(true);
  preset.department_slugs.length = 0;
  const second = captureCreation(actor, { ...draft, preset });
  expect(second?.target).toMatchObject({ account_type: "member", department_slugs: [] });
  expect(second?.target.request_id).not.toBe(first?.target.request_id);
  expect(first?.target.department_slugs).toHaveLength(4);
  for (const invalid of [
    { ...portalPreset(), department_slugs: ["ai"] },
    { ...portalPreset(), role_preset: "membership_admin" },
    { ...portalPreset(), role_preset: "full_admin" },
    { ...preset, department_slugs: ["ai", "ai"] },
  ] satisfies InvitationPreset[]) {
    expect(captureCreation(actor, { ...draft, preset: invalid })).toBeUndefined();
    expect(captureBatch(actor, draft, [{ ...draft, preset: invalid }])).toBeUndefined();
  }
});

test("editable rows inherit current defaults unless explicitly set to portal or no departments", () => {
  const preset: InvitationPreset = {
    account_type: "member",
    department_slugs: ["hardware", "ai"],
    role_preset: "operations_admin",
  };
  const settings = { ...draft, preset };
  const pasted = "a@b.c,a,A\n\nb@b.c,b,B\nc@b.c,c,C";
  const batch = captureBatch(actor, settings, pasted);
  expect(batch?.target.recipients[1]).toMatchObject({
    account_type: "member",
    department_slugs: ["ai", "hardware"],
    role_preset: "operations_admin",
  });
  const rows = parseRecipients(pasted, preset).inputs;
  const [first, second, third] = rows;
  if (!first || !second || !third) throw new Error("Expected editable rows");
  second.preset = portalPreset();
  third.preset = { account_type: "member", department_slugs: [], role_preset: "none" };
  const reviewed = captureBatch(actor, settings, rows);
  if (!reviewed) throw new Error("Expected a mixed batch");
  expect(reviewed.lines).toEqual([1, 2, 3]);
  expect(
    reviewed.target.recipients.map((r) => [r.account_type, r.department_slugs, r.role_preset]),
  ).toEqual([
    ["member", ["ai", "hardware"], "operations_admin"],
    ["portal", [], "none"],
    ["member", [], "none"],
  ]);
  expect(reviewed.target.recipients.every((r) => Object.isFrozen(r.department_slugs))).toBe(true);
  first.display = "New A";
  preset.role_preset = "activity_admin";
  third.preset.role_preset = "full_admin";
  preset.department_slugs.push("events");
  third.preset.department_slugs.push("networks");
  const changed = captureBatch(actor, settings, rows);
  expect(changed?.target.recipients[0]).toMatchObject({
    display_name: "New A",
    role_preset: "activity_admin",
    department_slugs: ["ai", "events", "hardware"],
  });
  expect(changed?.target.recipients[2]?.department_slugs).toEqual(["networks"]);
  if (!changed) throw new Error("Expected a new review");
  expect(invitationScope(changed)).toBe("full");
  expect(invitationScope(reviewed)).toBe("managed");
  expect(reviewed.target.recipients[0]?.role_preset).toBe("operations_admin");
  expect(reviewed.target.recipients[2]?.role_preset).toBe("none");
  expect(reviewed.target.recipients[0]?.department_slugs).toEqual(["ai", "hardware"]);
  expect(reviewed.target.recipients[2]?.department_slugs).toEqual([]);
  const ids = reviewed.target.recipients.map((r) => r.request_id);
  expect(changed?.target.recipients.some((r) => ids.includes(r.request_id))).toBe(false);
});

test("a pasted batch with a privileged default reviews only the resolved rows", () => {
  const preset: InvitationPreset = {
    account_type: "member",
    department_slugs: ["ai"],
    role_preset: "full_admin",
  };
  const settings = { ...draft, preset };
  const text = "a@b.c,a,A\n\nb@b.c,b,B";
  const direct = captureBatch(actor, settings, text);
  if (!direct) throw new Error("Expected a full batch");
  expect(direct.lines).toEqual([1, 3]);
  expect(invitationScope(direct)).toBe("full");
  const editable = parseRecipients(text, preset).inputs;
  for (const row of editable) row.preset = portalPreset();
  const overridden = captureBatch(actor, settings, editable);
  if (!overridden) throw new Error("Expected an ordinary batch");
  expect(invitationScope(overridden)).toBe("none");
  expect(direct.target.recipients.map((row) => row.role_preset)).toEqual([
    "full_admin",
    "full_admin",
  ]);
  expect(parseRecipients("a@b.c,a,A,full_admin", preset).issues).toEqual([
    { line: 1, problem: "columns" },
  ]);
  for (const invalid of ["access_admin", "full", "none ", "", null, ["activity_admin"], undefined])
    expect(validPreset("member", [], invalid)).toBe(false);
});

test("structured validation identifies every bad field on its current row and never truncates", () => {
  const rows = [
    { email: "a@b.c", login: "person", display: "First" },
    { email: " A@B.C ", login: "PERSON", display: "Bad\u200Bname" },
  ];
  expect(parseRecipients(rows).issues).toEqual([
    { line: 2, problem: "duplicateEmail" },
    { line: 2, problem: "duplicateLogin" },
    { line: 2, problem: "display" },
  ]);
  rows.shift();
  expect(parseRecipients(rows).issues).toEqual([{ line: 1, problem: "display" }]);
  const people = Array.from({ length: 21 }, (_, i) => ({
    email: `m${i}@b.c`,
    login: `m${i}`,
    display: "Member",
  }));
  expect(captureBatch(actor, draft, [])).toBeUndefined();
  expect(captureBatch(actor, draft, people)).toBeUndefined();
  expect(captureBatch(actor, draft, people.slice(1))?.target.recipients).toHaveLength(20);
});

test("pasted and editable batches resolve optional names independently on each review", () => {
  const text = "a@b.c\n\nb@b.c，Bee\nc@b.c\t\t Cloud \nd@b.c, , ";
  const parsed = parseRecipients(text);
  expect(parsed.count).toBe(4);
  expect(parsed.issues).toEqual([]);
  expect(parsed.inputs[0]).toEqual({ email: "a@b.c", login: "", display: "" });
  const pasted = captureBatch(actor, draft, text);
  const editable = captureBatch(actor, draft, parsed.inputs);
  if (!pasted || !editable) throw new Error("Expected valid batches");
  expect(pasted.lines).toEqual([1, 3, 4, 5]);
  for (const { target } of [pasted, editable]) {
    const [first, second, third, fourth] = target.recipients;
    if (!first || !third || !fourth) throw new Error("Missing recipient");
    for (const item of [first, third, fourth]) {
      expect(item.login_name).toMatch(/^user-[a-f0-9]{16}$/);
      expect(item.display_name).toBe(item === third ? "Cloud" : item.login_name);
    }
    expect(second).toMatchObject({ login_name: "bee", display_name: "bee" });
    expect(new Set(target.recipients.map((r) => r.login_name)).size).toBe(4);
  }
  expect(editable.target.recipients[0]?.login_name).not.toBe(
    pasted.target.recipients[0]?.login_name,
  );
  expect(parseRecipients("A@b.c\na@b.c\nb@b.c,Guest\nc@b.c,,\u200B").issues).toEqual([
    { line: 2, problem: "duplicateEmail" },
    { line: 3, problem: "login" },
    { line: 4, problem: "display" },
  ]);
});

test("pasted spreadsheet and comma-separated rows keep original lines and share the reviewed settings", () => {
  const text =
    " A@Example.org \tAlpha\tDoe, Jane\r\n\r\nb@example.org，beta，陈雨\nc@example.org, C, Sam Lee";
  const batch = captureBatch(actor, draft, text);
  if (!batch) throw new Error("Expected a batch");
  expect(batch.lines).toEqual([1, 3, 4]);
  expect(batch.target.ttl_us).toBe(604800000000);
  expect(batch.target.reason).toBe("Approved");
  expect(
    batch.target.recipients.map(({ email, login_name, display_name }) => [
      email,
      login_name,
      display_name,
    ]),
  ).toEqual([
    ["a@example.org", "alpha", "Doe, Jane"],
    ["b@example.org", "beta", "陈雨"],
    ["c@example.org", "c", "Sam Lee"],
  ]);
  expect(new Set(batch.target.recipients.map((row) => row.request_id)).size).toBe(3);
  expect(Object.isFrozen(batch.target.recipients)).toBe(true);
  expect(batch.target.recipients.every(Object.isFrozen)).toBe(true);
  for (const changes of [{ reason: "token: test" }, { ttl: "0" }])
    expect(captureBatch(actor, { ...draft, ...changes }, text)).toBeUndefined();
});

test("a batch rejects malformed, reserved, duplicated and excessive rows without silently dropping recipients", () => {
  const text =
    "a@b.c,abc,A\n\nA@B.C,def,B\nd@b.c,ABC,D\ne@b.c,guest,E\nf@b.c,f,\u200B\ninvalid,g,G\nextra,g,h,i";
  expect(parseRecipients(text).issues).toEqual([
    { line: 3, problem: "duplicateEmail" },
    { line: 4, problem: "duplicateLogin" },
    { line: 5, problem: "login" },
    { line: 6, problem: "display" },
    { line: 7, problem: "email" },
    { line: 8, problem: "columns" },
  ]);
  const limit = Array.from({ length: batchLimit }, (_, i) => `m${i}@b.c,m${i},Member`).join("\n");
  expect(captureBatch(actor, draft, limit)?.target.recipients).toHaveLength(20);
  for (const invalid of ["\n ", text, `${limit}\nlast@b.c,last,Last`])
    expect(captureBatch(actor, draft, invalid)).toBeUndefined();
});

test("an invalid D1 field or a sensitive reason cannot be reviewed", () => {
  for (const changes of [
    { email: "A..B@example.invalid" },
    { email: "A <a@example.invalid>" },
    { email: "a@b@c" },
    { email: "a@例子.test" },
    { login: "Guest" },
    { login: "ROOT" },
    { login: "-example" },
    { login: "a".repeat(129) },
    { display: "\u200B" },
    { display: "a\nb" },
    { display: "a".repeat(129) },
    { reason: "a@example.invalid" },
    { reason: "code 123456" },
    { reason: "token: test" },
    { reason: "a".repeat(43) },
    { reason: "保".repeat(241) },
    { reason: " " },
    { ttl: "31536000000001", unit: "microseconds" },
    { ttl: "0" },
    { ttl: "8761" },
    { ttl: "1e3" },
    { ttl: "1.5", unit: "microseconds" },
  ])
    expect(captureCreation(actor, { ...draft, ...changes })).toBeUndefined();
});

const row: Invitation = {
  id,
  login_name: "example",
  masked_email: "e…@example.invalid",
  account_type: "portal",
  department_slugs: [],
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
const page = { invitations: [row], next_cursor: null };

test("filters preserve a bounded time window and canonical creator, without implicitly selecting a request", () => {
  const filters = {
    ...initialSelection().filters,
    status: "expired",
    limit: 50,
    creator: " AF600000-0000-4000-8000-000000000001 ",
    from: "2026-01-01T00:00:00Z",
    to: "2026-04-01T00:00:00Z",
  };
  const result = invitationSearch(filters);
  expect(Object.fromEntries(new URLSearchParams(result.query))).toEqual({
    status: "expired",
    limit: "50",
    creator_id: "af600000-0000-4000-8000-000000000001",
    from: "2026-01-01T00:00:00.000Z",
    to: "2026-04-01T00:00:00.000Z",
  });
  expect(invitationSearch({ ...filters, to: "2026-04-01T00:00:01Z" }).error).toBe(
    "adminAudit.invalidTime",
  );
  expect(invitationSearch({ ...filters, creator: "not-an-id" }).error).toBe("adminAudit.invalidId");
  expect(invitationSearch({ ...filters, limit: 51 }).error).toBe("adminAudit.invalidFilter");
});

test("legacy records keep missing attribution and a used invitation can link its account", () => {
  const legacy: Invitation = {
    ...row,
    status: "used",
    used_at: row.created_at,
    creator_id: null,
    reason: null,
    user_id: actor,
  };
  expect(invitationDetail(legacy, id)).toEqual(legacy);
  expect(invitationDetail({ ...legacy, revoked_at: row.created_at }, id)).toBeUndefined();
});

test("invitation reads require complete canonical role sets and never infer grants for a portal", () => {
  const member: Invitation = { ...row, account_type: "member", department_slugs: ["ai", "events"] };
  expect(invitationDetail(member, id)).toEqual(member);
  for (const roles of [
    ["membership_admin"],
    ["activity_admin"],
    ["activity_admin", "membership_admin"],
    ["access_admin", "activity_admin", "membership_admin"],
  ] satisfies Invitation["roles"][]) {
    const record = { ...member, roles };
    expect(invitationDetail(record, id)).toEqual(record);
    expect(invitationDetail({ ...row, roles }, id)).toBeUndefined();
    expect(
      recoveredInvitation({ ...page, invitations: [record] }, actor)?.invitations[0]?.roles,
    ).toEqual(roles);
  }
  for (const fields of [
    { account_type: undefined },
    { account_type: "membership_admin" },
    { account_type: "portal" },
    { department_slugs: null },
    { department_slugs: ["ai", "ai"] },
    { department_slugs: ["hardware", "events"] },
    { department_slugs: ["other"] },
    { roles: ["access_admin"] },
    { roles: null },
    { roles: undefined },
    { roles: ["operations_admin"] },
    { roles: ["activity_admin", "activity_admin"] },
    { roles: ["access_admin", "membership_admin"] },
    { roles: ["access_admin", "activity_admin"] },
    { roles: ["membership_admin", "activity_admin"] },
    { roles: ["membership_admin", "activity_admin", "access_admin"] },
    { role_preset: "none" },
    { approval_access_id: actor },
  ]) {
    expect(invitationDetail({ ...member, ...fields }, id)).toBeUndefined();
  }
});

test("directory reads are masked and scoped to the selected invitation or own request", () => {
  expect(invitationDetail(row, id)).toEqual(row);
  expect(invitationDetail(row, actor)).toBeUndefined();
  for (const leak of [
    { email: draft.email },
    { token: "secret" },
    { masked_email: "example@example.invalid" },
  ]) {
    expect(invitationPage({ ...page, invitations: [{ ...row, ...leak }] })).toBeUndefined();
  }
  expect(recoveredInvitation(page, actor)?.invitations[0]?.id).toBe(id);
  expect(recoveredInvitation(page, id)).toBeUndefined();
  expect(recoveredInvitation({ ...page, invitations: [row, row] }, actor)).toBeUndefined();
  expect(recoveredInvitation({ ...page, next_cursor: "more" }, actor)).toBeUndefined();
  const second = { ...row, id: actor, login_name: "second" };
  const batch = { ...page, invitations: [row, second] };
  expect(recoveredInvitation(batch, actor, 2)).toEqual(batch);
  expect(recoveredInvitation(page, actor, 2)).toBeUndefined();
  expect(
    recoveredInvitation({ ...page, invitations: [row, { ...second, creator_id: id }] }, actor, 2),
  ).toBeUndefined();
});

test("revocation keeps the exact original settings even if the selected record later changes", () => {
  const source: Invitation = {
    ...row,
    account_type: "member",
    department_slugs: ["ai"],
    roles: ["access_admin", "activity_admin", "membership_admin"],
  };
  const intent = captureRevocation(actor, source, "Replace");
  if (!intent) throw new Error("Expected a revocation");
  source.roles.length = 0;
  source.department_slugs.length = 0;
  expect(invitationScope(intent)).toBe("full");
  expect(intent.preset).toEqual({
    account_type: "member",
    department_slugs: ["ai"],
    role_preset: "full_admin",
  });
  expect(Object.isFrozen(intent.preset)).toBe(true);
  expect(Object.isFrozen(intent.preset.department_slugs)).toBe(true);
  expect(intent.target).toEqual({ invitation_id: id, reason: "Replace" });
  expect(
    captureRevocation(actor, { ...source, roles: ["access_admin"] }, "Replace"),
  ).toBeUndefined();
});

test("only an active invitation can be revoked, with an explicit safe reason", () => {
  expect(captureRevocation(actor, row, "  Superseded ")?.target).toEqual({
    invitation_id: id,
    reason: "Superseded",
  });
  expect(captureRevocation(actor, row, " ")).toBeUndefined();
  for (const status of ["used", "revoked", "expired"] as const) {
    expect(captureRevocation(actor, { ...row, status }, "Superseded")).toBeUndefined();
  }
});
