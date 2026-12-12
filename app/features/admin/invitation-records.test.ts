import { expect, test } from "bun:test";
import { initialSelection, invitationSearch } from "./invitation-filters";
import { captureCreation, captureRevocation, type InvitationDraft } from "./invitation-intent";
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
    { display: " ".repeat(128) },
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
