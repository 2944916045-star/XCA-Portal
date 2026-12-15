import type { components } from "../../../backend/api/openapi.generated";
import { isUUID } from "../../utils/uuid";
import { roleBundles } from "./role-presets";

export type EffectivePermissions = components["schemas"]["EffectivePermissions"];
export type Permission = components["schemas"]["RBACPermission"];
export type Role = components["schemas"]["RBACRole"];
export type Scope = components["schemas"]["RBACScope"];

const grants = {
  access_admin: [
    "rbac.catalog.read",
    "rbac.assignment.read",
    "rbac.assignment.grant",
    "rbac.assignment.revoke",
    "audit.rbac.read",
  ],
  membership_admin: [
    "membership.read",
    "membership.status.manage",
    "department.assignment.manage",
    "invitation.read",
    "invitation.create",
    "invitation.revoke",
    "audit.membership.read",
  ],
  activity_admin: [
    "activity.manage",
    "activity.publish",
    "activity.registration.manage",
    "activity.attendance.manage",
    "activity.audit.read",
  ],
} as const satisfies Record<Role, readonly Permission[]>;

export function isRole(value: unknown): value is Role {
  return typeof value === "string" && Object.hasOwn(grants, value);
}

export function matchesRolePermissions(role: Role, permissions: unknown): boolean {
  const expected = grants[role];
  return (
    Array.isArray(permissions) &&
    permissions.length === expected.length &&
    expected.every((permission) => permissions.includes(permission))
  );
}

function record(value: unknown, keys: readonly string[]): value is Record<string, unknown> {
  return (
    typeof value === "object" &&
    value !== null &&
    !Array.isArray(value) &&
    Object.keys(value).length === keys.length &&
    keys.every((key) => Object.hasOwn(value, key))
  );
}

export function parsePermissions(value: unknown): EffectivePermissions | undefined {
  if (
    !record(value, ["user_id", "roles", "permissions"]) ||
    !isUUID(value.user_id) ||
    !Array.isArray(value.roles) ||
    !Array.isArray(value.permissions) ||
    value.roles.length > Object.keys(grants).length
  )
    return;
  const seen = new Set<Role>();
  const permissible = new Set<Permission>();
  const roles: EffectivePermissions["roles"] = [];
  for (const entry of value.roles) {
    if (!record(entry, ["role", "scope"]) || !isRole(entry.role) || seen.has(entry.role)) return;
    if (!record(entry.scope, ["type"]) || entry.scope.type !== "global") return;
    seen.add(entry.role);
    roles.push({ role: entry.role, scope: { type: "global" } });
    for (const permission of grants[entry.role]) permissible.add(permission);
  }
  if (seen.has("access_admin") && !roleBundles.full_admin.every((role) => seen.has(role))) return;
  // A partial or oversized response is not the effective union of these roles.
  // 缺项或多项的响应不是这些角色的有效权限并集。
  if (value.permissions.length !== permissible.size) return;
  const permissions: Permission[] = [];
  for (const entry of value.permissions) {
    if (!permissible.delete(entry)) return;
    permissions.push(entry);
  }
  return { user_id: value.user_id, roles, permissions };
}

export type PermissionResult =
  | { status: "ready"; value: EffectivePermissions }
  | { status: "unauthenticated" | "denied" | "unavailable" };

export async function readPermissions(signal: AbortSignal): Promise<PermissionResult> {
  try {
    const response = await fetch("/api/v1/account/permissions", {
      credentials: "same-origin",
      cache: "no-store",
      signal: AbortSignal.any([signal, AbortSignal.timeout(12_000)]),
    });
    if (response.status === 401) return { status: "unauthenticated" };
    if (response.status === 403) return { status: "denied" };
    if (response.status !== 200) return { status: "unavailable" };
    const value = parsePermissions(await response.json());
    return value ? { status: "ready", value } : { status: "unavailable" };
  } catch {
    return { status: "unavailable" };
  }
}
