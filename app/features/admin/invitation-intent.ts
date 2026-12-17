import type { components } from "../../../backend/api/openapi.generated";
import { normalizedLogin } from "../../utils/login";
import { isUUID } from "../../utils/uuid";
import { validAdminReason } from "../authorization/reason";
import {
  capturePreset,
  type InvitationPreset,
  portalPreset,
  rolePresetFor,
  validPreset,
} from "./invitation-preset";
import type { Invitation } from "./invitation-records";

type Schema = components["schemas"];
export interface RecipientDraft {
  email: string;
  login: string;
  display: string;
  preset?: InvitationPreset;
}
export type InvitationList = string | (RecipientDraft & { key: number })[];

export interface InvitationDraft extends RecipientDraft {
  preset: InvitationPreset;
  ttl: string;
  unit: string;
  reason: string;
}

type Creation = Readonly<{
  kind: "create";
  actor: string;
  target: Readonly<Required<Schema["InvitationCreateTarget"]>>;
  duration: string;
  unit: LifetimeUnit;
}>;
type Batch = Readonly<{
  kind: "batch";
  actor: string;
  target: Readonly<
    Omit<Schema["InvitationBatchTarget"], "recipients"> & {
      recipients: Readonly<Required<Schema["InvitationRecipient"]>>[];
    }
  >;
  duration: string;
  unit: LifetimeUnit;
  lines: readonly number[];
}>;
type Revocation = Readonly<{
  kind: "revoke";
  actor: string;
  target: Readonly<Schema["InvitationRevokeTarget"]>;
  preset: Readonly<InvitationPreset>;
  login: string;
  masked: string;
}>;
export type InvitationIntent = Creation | Batch | Revocation;
export const batchLimit = 20;

export function invitationScope(intent: InvitationIntent) {
  if (intent.kind === "batch") {
    let managed = false;
    for (const row of intent.target.recipients) {
      if (row.role_preset === "full_admin") return "full";
      if (row.role_preset !== "none") managed = true;
    }
    return managed ? "managed" : "none";
  }
  const { role_preset } = intent.kind === "create" ? intent.target : intent.preset;
  return role_preset === "full_admin" ? "full" : role_preset === "none" ? "none" : "managed";
}

const factors = {
  hours: 3600000000,
  days: 86400000000,
  minutes: 60000000,
  seconds: 1000000,
  microseconds: 1,
};
type LifetimeUnit = keyof typeof factors;
export const lifetimeUnits = Object.keys(factors) as LifetimeUnit[];

function lifetime(duration: string, unit: string) {
  const key = lifetimeUnits.find((k) => k === unit);
  if (!key || !/^\d{1,14}$/.test(duration)) return;
  const us = Number(duration) * factors[key];
  if (us >= 1 && us <= 31536000000000) return { us, unit: key };
}

// D1 remains authoritative for address parsing and uniqueness; reject invalid dot atoms before the prompt.
// 邮箱解析和唯一性以 D1 为准，确认前先拒绝明显不合法的点分地址。
function validEmail(email: string) {
  if (email.length > 254 || !/^[!-~]+$/.test(email)) return false;
  const parts = email.split("@");
  const [local, domain] = parts;
  if (parts.length !== 2 || !local || !domain) return false;
  const atom = /^[a-z0-9!#$%&'*+/=?^_`{|}~-]+$/;
  return (
    local.split(".").every((part) => atom.test(part)) &&
    (domain.split(".").every((part) => atom.test(part)) || /^\[[0-9a-f:.]+\]$/.test(domain))
  );
}

// Empty names are valid until review; undefined marks an invalid field.
// 名称留空时在核对邀请时补齐，undefined 表示输入不合法。
function recipientFields(draft: RecipientDraft) {
  const email = draft.email.trim().toLowerCase();
  const login = draft.login.trim();
  const display = draft.display.trim();
  return {
    email: validEmail(email) ? email : undefined,
    login: login && normalizedLogin(login),
    display: /^[^\p{Cc}\p{Cf}\p{Cs}]{0,128}$/u.test(display) ? display : undefined,
  };
}

export function invitationFields(draft: InvitationDraft) {
  return {
    ...recipientFields(draft),
    preset: validPreset(
      draft.preset.account_type,
      draft.preset.department_slugs,
      draft.preset.role_preset,
    ),
    ttl: lifetime(draft.ttl.trim(), draft.unit),
    reason: validAdminReason(draft.reason) ? draft.reason.trim() : undefined,
  };
}

export type RecipientProblem =
  | "columns"
  | "email"
  | "login"
  | "display"
  | "duplicateEmail"
  | "duplicateLogin"
  | "preset";
type Source = string | readonly RecipientDraft[];
type Issue = { line: number; problem: RecipientProblem };

function checkIdentity(
  input: RecipientDraft,
  line: number,
  issues: Issue[],
  emails: Set<string>,
  logins: Set<string>,
) {
  const { email, login, display } = recipientFields(input);
  if (!email) issues.push({ line, problem: "email" });
  else if (emails.has(email)) issues.push({ line, problem: "duplicateEmail" });
  else emails.add(email);
  if (login === undefined) issues.push({ line, problem: "login" });
  else if (login) {
    if (logins.has(login)) issues.push({ line, problem: "duplicateLogin" });
    else logins.add(login);
  }
  if (display === undefined) issues.push({ line, problem: "display" });
  if (email && login !== undefined && display !== undefined && issues.at(-1)?.line !== line)
    return { email, login_name: login, display_name: display };
}

export function parseRecipients(source: Source, defaults = portalPreset()) {
  const inputs: RecipientDraft[] = [];
  const rows: {
    line: number;
    email: string;
    login_name: string;
    display_name: string;
    preset: InvitationPreset;
  }[] = [];
  const issues: Issue[] = [];
  const emails = new Set<string>();
  const logins = new Set<string>();
  let count = 0;
  const lines = typeof source === "string" ? source.split(/\r\n?|\n/) : source;
  for (const [index, raw] of lines.entries()) {
    if (typeof raw === "string" && !raw.trim()) continue;
    count++;
    if (count > batchLimit) continue;
    const line = index + 1;
    let input: RecipientDraft;
    if (typeof raw === "string") {
      const parts = raw.split(raw.includes("\t") ? "\t" : /[,，]/);
      if (parts.length > 3) {
        issues.push({ line, problem: "columns" });
        continue;
      }
      const [email = "", login = "", display = ""] = parts;
      input = { email, login, display };
      inputs.push(input);
    } else input = raw;
    const identity = checkIdentity(input, line, issues, emails, logins);
    const preset = input.preset ?? defaults;
    if (!validPreset(preset.account_type, preset.department_slugs, preset.role_preset))
      issues.push({ line, problem: "preset" });
    else if (identity) rows.push({ line, ...identity, preset });
  }
  return { count, rows, issues, inputs, valid: count > 0 && rows.length === count };
}

function initialLogin() {
  const id = crypto.randomUUID();
  return `user-${id.slice(0, 8)}${id.slice(-8)}`;
}

function captureRecipient(email: string, login: string, display: string, preset: InvitationPreset) {
  const login_name = login || initialLogin();
  return {
    email,
    login_name,
    display_name: display || login_name,
    ...capturePreset(preset),
    request_id: crypto.randomUUID(),
  };
}

export function captureBatch(
  actor: string,
  draft: InvitationDraft,
  source: Source,
): Batch | undefined {
  const { ttl, reason, preset } = invitationFields(draft);
  const { rows, valid } = parseRecipients(source, draft.preset);
  if (!isUUID(actor) || !valid || !ttl || !reason || !preset) return;
  const recipients = rows.map(({ email, login_name, display_name, preset }) =>
    Object.freeze(captureRecipient(email, login_name, display_name, preset)),
  );
  Object.freeze(recipients);
  return Object.freeze({
    kind: "batch",
    actor,
    target: Object.freeze({ recipients, ttl_us: ttl.us, reason }),
    duration: draft.ttl.trim(),
    unit: ttl.unit,
    lines: Object.freeze(rows.map(({ line }) => line)),
  });
}

export function captureCreation(actor: string, draft: InvitationDraft): Creation | undefined {
  const { email, login, display, ttl, reason, preset } = invitationFields(draft);
  if (!isUUID(actor) || !email || login === undefined || display === undefined) return;
  if (!ttl || !reason || !preset) return;
  const target = Object.freeze({
    ...captureRecipient(email, login, display, draft.preset),
    ttl_us: ttl.us,
    reason,
  });
  return Object.freeze({
    kind: "create",
    actor,
    target,
    duration: draft.ttl.trim(),
    unit: ttl.unit,
  });
}

export function captureRevocation(
  actor: string,
  row: Invitation,
  input: string,
): Revocation | undefined {
  if (!isUUID(actor) || !isUUID(row.id) || row.status !== "active" || !validAdminReason(input))
    return;
  const { account_type, department_slugs } = row;
  const role_preset = rolePresetFor(row.roles);
  if (!role_preset || !validPreset(account_type, department_slugs, role_preset)) return;
  const target = Object.freeze({ invitation_id: row.id, reason: input.trim() });
  return Object.freeze({
    kind: "revoke",
    actor,
    target,
    preset: Object.freeze(capturePreset({ account_type, department_slugs, role_preset })),
    login: row.login_name,
    masked: row.masked_email,
  });
}
