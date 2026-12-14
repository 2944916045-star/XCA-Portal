import type { components } from "../../../backend/api/openapi.generated";
import { isUUID } from "../../utils/uuid";
import { type Fetcher, send } from "../auth/session/http";

export type DelegableRole = components["schemas"]["DelegableRBACRole"];

export type AssignmentRequest = Readonly<
  | { action: "grant"; userId: string; role?: DelegableRole; reason: string }
  | { action: "revoke"; userId: string; role?: DelegableRole; assignmentId: string; reason: string }
>;

export type AssignmentObservation =
  | { state: "active" | "revoked"; assignmentId: string }
  | { state: "absent" | "denied" | "unauthenticated" | "unknown" };

export const assignmentsPath = "/api/v1/rbac/assignments";

export function record(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function assignmentRow(value: unknown, userId: string, role: DelegableRole) {
  if (
    !record(value) ||
    !isUUID(value.id) ||
    value.user_id !== userId ||
    value.role !== role ||
    !record(value.scope) ||
    value.scope.type !== "global" ||
    Object.keys(value.scope).length !== 1 ||
    (value.revoked_at !== null &&
      !(typeof value.revoked_at === "string" && Number.isFinite(Date.parse(value.revoked_at))))
  )
    return;
  return { id: value.id, active: value.revoked_at === null };
}

export function confirmedAssignment(value: unknown, input: AssignmentRequest, actor: string) {
  const row = assignmentRow(value, input.userId, input.role ?? "membership_admin");
  if (!row || !record(value)) return;
  if (input.action === "grant")
    return row.active &&
      value.granted_by === actor &&
      value.grant_source === "web" &&
      value.grant_reason === input.reason
      ? row.id
      : undefined;
  return !row.active &&
    row.id === input.assignmentId &&
    value.revoked_by === actor &&
    value.revoke_source === "web" &&
    value.revoke_reason === input.reason
    ? row.id
    : undefined;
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
  const query = new URLSearchParams({
    user_id: input.userId,
    role,
    active_only: String(activeOnly),
    limit: activeOnly ? "1" : "100",
  });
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
      assignments.length > (activeOnly ? 1 : 100) ||
      (cursor !== null && (!isUUID(cursor) || seen.has(cursor) || activeOnly))
    )
      return { state: "unknown" };
    for (const entry of assignments) {
      const row = assignmentRow(entry, input.userId, role);
      if (!row || (activeOnly && !row.active)) return { state: "unknown" };
      if (input.action === "grant" || row.id === input.assignmentId)
        return { state: row.active ? "active" : "revoked", assignmentId: row.id };
    }
    if (cursor === null) return { state: "absent" };
    seen.add(cursor);
    query.set("cursor", cursor);
  }
}
