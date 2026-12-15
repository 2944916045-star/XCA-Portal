import { isUUID } from "../../utils/uuid";
import { type Fetcher, send } from "../auth/session/http";
import { isRole, type Role } from "./client";
import { type DelegableRole, type RoleBundle, roleBundles } from "./role-presets";

export type AssignmentRequest = Readonly<
  { userId: string; reason: string } & (
    | { action: "grant"; role?: DelegableRole; bundle?: never }
    | { action: "grant"; bundle: RoleBundle; role?: never }
    | { action: "revoke"; assignmentId: string; role?: DelegableRole; bundle?: never }
  )
>;

export type AssignmentObservation =
  | { state: "active" | "revoked"; assignmentId: string }
  | { state: "complete" | "incomplete" | "absent" | "denied" | "unauthenticated" | "unknown" };

export const assignmentsPath = "/api/v1/rbac/assignments";

export function record(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function assignmentRow(value: unknown, userId: string) {
  if (
    !record(value) ||
    !isUUID(value.id) ||
    value.user_id !== userId ||
    !isRole(value.role) ||
    !record(value.scope) ||
    value.scope.type !== "global" ||
    Object.keys(value.scope).length !== 1 ||
    (value.revoked_at !== null &&
      !(typeof value.revoked_at === "string" && Number.isFinite(Date.parse(value.revoked_at))))
  )
    return;
  return { id: value.id, role: value.role, active: value.revoked_at === null };
}

function granted(value: unknown, input: AssignmentRequest, actor: string) {
  const row = assignmentRow(value, input.userId);
  if (
    row?.active &&
    record(value) &&
    value.granted_by === actor &&
    value.grant_source === "web" &&
    value.grant_reason === input.reason
  )
    return row;
}

export function confirmedAssignment(value: unknown, input: AssignmentRequest, actor: string) {
  if (!record(value)) return;
  if (input.bundle) {
    const roles = new Set<Role>(roleBundles[input.bundle]);
    const rows: unknown = value.assignments;
    if (!Array.isArray(rows) || rows.length > roles.size || Object.keys(value).length !== 1) return;
    const assignmentIds: string[] = [];
    for (const entry of rows) {
      const row = granted(entry, input, actor);
      if (!row || !roles.delete(row.role) || assignmentIds.includes(row.id)) return;
      assignmentIds.push(row.id);
    }
    return { assignmentIds };
  }
  const role = input.role ?? "membership_admin";
  if (input.action === "grant") {
    const row = granted(value, input, actor);
    return row?.role === role ? { assignmentId: row.id } : undefined;
  }
  const row = assignmentRow(value, input.userId);
  if (row?.role !== role) return;
  return !row.active &&
    row.id === input.assignmentId &&
    value.revoked_by === actor &&
    value.revoke_source === "web" &&
    value.revoke_reason === input.reason
    ? { assignmentId: row.id }
    : undefined;
}

function observeBundle(rows: unknown[], userId: string, bundle: RoleBundle): AssignmentObservation {
  const roles = new Set<Role>();
  const ids = new Set<string>();
  for (const entry of rows) {
    const row = assignmentRow(entry, userId);
    if (!row?.active || roles.has(row.role) || ids.has(row.id)) return { state: "unknown" };
    roles.add(row.role);
    ids.add(row.id);
  }
  return {
    state: roleBundles[bundle].every((role) => roles.has(role)) ? "complete" : "incomplete",
  };
}

// An observation describes the current record, not which request caused its state.
// 查询结果表示当前分配状态，不用于推断是哪一次请求导致了变更。
export async function observeAssignment(
  fetcher: Fetcher,
  input: AssignmentRequest,
  signal: AbortSignal,
  activeOnly: boolean,
): Promise<AssignmentObservation> {
  const role = input.role ?? "membership_admin";
  const limit = input.bundle ? 3 : activeOnly ? 1 : 100;
  const query = new URLSearchParams({ user_id: input.userId });
  if (!input.bundle) query.set("role", role);
  query.set("active_only", String(activeOnly));
  query.set("limit", String(limit));
  const seen = new Set<string>();
  const deadline = AbortSignal.any([signal, AbortSignal.timeout(12_000)]);
  for (;;) {
    const reply = await send(fetcher, `${assignmentsPath}?${query}`, undefined, deadline, 12_000);
    if (reply?.response.status === 401) return { state: "unauthenticated" };
    if (reply?.response.status === 403) return { state: "denied" };
    if (reply?.response.status !== 200 || !record(reply.body)) return { state: "unknown" };
    const { assignments, next_cursor: cursor } = reply.body;
    if (
      !Array.isArray(assignments) ||
      assignments.length > limit ||
      (cursor !== null && (!isUUID(cursor) || seen.has(cursor) || activeOnly))
    )
      return { state: "unknown" };
    if (input.bundle) return observeBundle(assignments, input.userId, input.bundle);
    for (const entry of assignments) {
      const row = assignmentRow(entry, input.userId);
      if (row?.role !== role || (activeOnly && !row.active)) return { state: "unknown" };
      if (input.action === "grant" || row.id === input.assignmentId)
        return { state: row.active ? "active" : "revoked", assignmentId: row.id };
    }
    if (cursor === null) return { state: "absent" };
    seen.add(cursor);
    query.set("cursor", cursor);
  }
}
