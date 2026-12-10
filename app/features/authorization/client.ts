import type { components } from "../../../backend/api/openapi.generated";
import { isUUID } from "../../utils/uuid";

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
  ],
  membership_admin: ["membership.read", "membership.status.manage", "department.assignment.manage"],
} as const satisfies Record<Role, readonly Permission[]>;

function isRole(value: unknown): value is Role {
  return typeof value === "string" && Object.hasOwn(grants, value);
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
    value.roles.length > 2 ||
    value.permissions.length > 7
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
  const permissions: Permission[] = [];
  for (const entry of value.permissions) {
    const permission = [...permissible].find((item) => item === entry);
    if (!permission) return;
    permissible.delete(permission);
    permissions.push(permission);
  }
  // The directory is static, so a partial response cannot be treated as authoritative.
  // 权限目录是固定的，缺少条目的响应不能作为可信结果。
  if (permissible.size > 0) return;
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
