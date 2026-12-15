import type { components } from "../../../backend/api/openapi.generated";
import { isUUID } from "../../utils/uuid";
import { record } from "../authorization/assignment-records";
import { rolePresetFor, validPreset } from "./invitation-preset";

type Schema = components["schemas"];
export type Invitation = Schema["AdminInvitation"];
export type InvitationPage = Schema["InvitationPage"];
export type InvitationCreated = Schema["InvitationCreated"];
export const invitationsPath = "/api/v1/admin/invitations";
export const invitationStatuses = [
  "active",
  "used",
  "expired",
  "revoked",
] as const satisfies Invitation["status"][];

function timestamp(value: unknown) {
  return typeof value === "string" && Number.isFinite(Date.parse(value));
}

function invitation(value: unknown): value is Invitation {
  if (!record(value) || Object.keys(value).length !== 15) return false;
  const {
    id,
    masked_email,
    login_name,
    account_type,
    department_slugs,
    status,
    created_at,
    expires_at,
    used_at,
    revoked_at,
    user_id,
    creator_id,
    operator,
    reason,
  } = value;
  return (
    isUUID(id) &&
    typeof masked_email === "string" &&
    /^[^@\s]?…@[^@\s]+$/u.test(masked_email) &&
    typeof login_name === "string" &&
    /^[a-z0-9][a-z0-9_-]{0,127}$/.test(login_name) &&
    validPreset(account_type, department_slugs, rolePresetFor(value.roles)) &&
    department_slugs.every((slug, i) => i === 0 || (department_slugs[i - 1] ?? "") < slug) &&
    invitationStatuses.some((item) => item === status) &&
    timestamp(created_at) &&
    timestamp(expires_at) &&
    (status === "used" ? timestamp(used_at) : used_at === null) &&
    (status === "revoked" ? timestamp(revoked_at) : revoked_at === null) &&
    (user_id === null || (status === "used" && isUUID(user_id))) &&
    (creator_id === null || isUUID(creator_id)) &&
    (operator === null ||
      (typeof operator === "string" && /^[^\p{Cc}@]{1,120}$/u.test(operator))) &&
    (reason === null || (typeof reason === "string" && /^[^\p{Cc}@]{1,240}$/u.test(reason)))
  );
}

export function invitationDetail(raw: unknown, id: string): Invitation | undefined {
  if (invitation(raw) && raw.id === id) return raw;
}

export function invitationPage(raw: unknown): InvitationPage | undefined {
  if (!record(raw) || Object.keys(raw).length !== 2) return;
  const { invitations, next_cursor } = raw;
  if (!Array.isArray(invitations) || invitations.length > 50 || !invitations.every(invitation))
    return;
  if (
    next_cursor !== null &&
    (typeof next_cursor !== "string" ||
      !/^[A-Za-z0-9_-]{1,100}$/.test(next_cursor) ||
      !invitations.length)
  )
    return;
  return { invitations, next_cursor };
}

// A batch commits as a unit, and reconciliation never restores its activation links.
// 整批邀请在同一事务提交，核对记录时无法取回激活链接。
export function recoveredInvitation(
  raw: unknown,
  actor: string,
  count = 1,
): InvitationPage | undefined {
  const page = invitationPage(raw);
  if (!page || page.next_cursor || (page.invitations.length && page.invitations.length !== count))
    return;
  if (
    page.invitations.some((item) => item.creator_id !== actor) ||
    new Set(page.invitations.map((item) => item.id)).size !== page.invitations.length
  )
    return;
  return page;
}

export function confirmedBatch(
  raw: unknown,
  actor: string,
  target: Schema["InvitationBatchTarget"],
): InvitationCreated[] | undefined {
  if (!Array.isArray(raw) || raw.length !== target.recipients.length || !raw.length) return;
  const items: InvitationCreated[] = [];
  const ids = new Set<string>();
  const tokens = new Set<string>();
  for (const [i, recipient] of target.recipients.entries()) {
    const item = confirmedCreation(raw[i], actor, {
      ...recipient,
      ttl_us: target.ttl_us,
      reason: target.reason,
    });
    if (!item || ids.has(item.invitation.id) || tokens.has(item.token)) return;
    ids.add(item.invitation.id);
    tokens.add(item.token);
    items.push(item);
  }
  return items;
}

export function confirmedCreation(
  raw: unknown,
  actor: string,
  target: Schema["InvitationCreateTarget"],
): InvitationCreated | undefined {
  if (!record(raw) || Object.keys(raw).length !== 2) return;
  const { invitation: item, token } = raw;
  if (
    !invitation(item) ||
    item.creator_id !== actor ||
    item.login_name !== target.login_name ||
    item.account_type !== (target.account_type ?? "portal") ||
    rolePresetFor(item.roles) !== (target.role_preset ?? "none") ||
    item.department_slugs.length !== (target.department_slugs?.length ?? 0) ||
    item.department_slugs.some((slug, i) => slug !== target.department_slugs?.[i]) ||
    item.reason !== target.reason ||
    (item.status !== "active" && item.status !== "expired") ||
    typeof token !== "string" ||
    !/^[A-Za-z0-9_-]{42}[AEIMQUYcgkosw048]$/.test(token)
  )
    return;
  const [local, domain] = target.email.split("@");
  if (!local || item.masked_email !== `${local.length > 1 ? local[0] : ""}…@${domain}`) return;
  return { invitation: item, token };
}
