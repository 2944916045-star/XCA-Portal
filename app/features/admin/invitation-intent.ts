import type { components } from "../../../backend/api/openapi.generated";
import { isUUID } from "../../utils/uuid";
import { validAdminReason } from "../authorization/reason";
import type { Invitation } from "./invitation-records";

type Schema = components["schemas"];
export interface InvitationDraft {
  email: string;
  login: string;
  display: string;
  ttl: string;
  unit: string;
  reason: string;
}

type Creation = Readonly<{
  kind: "create";
  actor: string;
  target: Readonly<Schema["InvitationCreateTarget"]>;
  duration: string;
  unit: LifetimeUnit;
}>;
type Batch = Readonly<{
  kind: "batch";
  actor: string;
  target: Readonly<Schema["InvitationBatchTarget"]>;
  duration: string;
  unit: LifetimeUnit;
  lines: readonly number[];
}>;
type Revocation = Readonly<{
  kind: "revoke";
  actor: string;
  target: Readonly<Schema["InvitationRevokeTarget"]>;
  login: string;
  masked: string;
}>;
export type InvitationIntent = Creation | Batch | Revocation;
export const batchLimit = 20;

const reserved = [
  "guest",
  "anonymous",
  "admin",
  "administrator",
  "root",
  "system",
  "support",
  "null",
];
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

function recipientFields(draft: Pick<InvitationDraft, "email" | "login" | "display">) {
  const email = draft.email.trim().toLowerCase();
  const login = draft.login.trim().toLowerCase();
  const display = draft.display.trim();
  return {
    email: validEmail(email) ? email : undefined,
    login:
      /^[a-z0-9][a-z0-9_-]{0,127}$/.test(login) && !reserved.includes(login) ? login : undefined,
    display: /^[^\p{Cc}\p{Cf}\p{Cs}]{1,128}$/u.test(display) ? display : undefined,
  };
}

export function invitationFields(draft: InvitationDraft) {
  return {
    ...recipientFields(draft),
    ttl: lifetime(draft.ttl.trim(), draft.unit),
    reason: validAdminReason(draft.reason) ? draft.reason.trim() : undefined,
  };
}

type Recipient = Omit<Schema["InvitationRecipient"], "request_id">;
type Problem = "columns" | "email" | "login" | "display" | "duplicateEmail" | "duplicateLogin";

export function parseRecipients(text: string) {
  const rows: { line: number; recipient: Recipient }[] = [];
  const issues: { line: number; problem: Problem }[] = [];
  const emails = new Set<string>();
  const logins = new Set<string>();
  let count = 0;
  for (const [index, raw] of text.split(/\r\n?|\n/).entries()) {
    if (!raw.trim()) continue;
    count++;
    if (count > batchLimit) continue;
    const line = index + 1;
    const parts = raw.split(raw.includes("\t") ? "\t" : /[,，]/);
    if (parts.length !== 3) {
      issues.push({ line, problem: "columns" });
      continue;
    }
    const [address = "", name = "", label = ""] = parts;
    const { email, login, display } = recipientFields({
      email: address,
      login: name,
      display: label,
    });
    if (!email) issues.push({ line, problem: "email" });
    else if (!login) issues.push({ line, problem: "login" });
    else if (!display) issues.push({ line, problem: "display" });
    else if (emails.has(email)) issues.push({ line, problem: "duplicateEmail" });
    else if (logins.has(login)) issues.push({ line, problem: "duplicateLogin" });
    else {
      emails.add(email);
      logins.add(login);
      rows.push({ line, recipient: { email, login_name: login, display_name: display } });
    }
  }
  return { count, rows, issues, valid: count > 0 && rows.length === count };
}

export function captureBatch(
  actor: string,
  draft: InvitationDraft,
  text: string,
): Batch | undefined {
  const { ttl, reason } = invitationFields(draft);
  const { rows, valid } = parseRecipients(text);
  if (!isUUID(actor) || !valid || !ttl || !reason) return;
  const recipients = rows.map(({ recipient }) =>
    Object.freeze({ ...recipient, request_id: crypto.randomUUID() }),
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
  const { email, login, display, ttl, reason } = invitationFields(draft);
  if (!isUUID(actor) || !email || !login || !display || !ttl || !reason) return;
  const target = Object.freeze({
    email,
    login_name: login,
    display_name: display,
    ttl_us: ttl.us,
    reason,
    request_id: crypto.randomUUID(),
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
  const target = Object.freeze({ invitation_id: row.id, reason: input.trim() });
  return Object.freeze({
    kind: "revoke",
    actor,
    target,
    login: row.login_name,
    masked: row.masked_email,
  });
}
