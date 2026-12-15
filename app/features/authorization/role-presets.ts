import type { components } from "../../../backend/api/openapi.generated";

type Schema = components["schemas"];
export type RoleBundle = Schema["RBACBundle"];
export type DelegableRole = Schema["DelegableRBACRole"];
export type RolePreset = DelegableRole | RoleBundle;

export const roleBundles = {
  operations_admin: ["activity_admin", "membership_admin"],
  full_admin: ["access_admin", "activity_admin", "membership_admin"],
} as const satisfies Record<RoleBundle, readonly Schema["RBACRole"][]>;

export const rolePresets = [
  "membership_admin",
  "activity_admin",
  "operations_admin",
  "full_admin",
] as const satisfies readonly RolePreset[];

export function isRoleBundle(value: unknown): value is RoleBundle {
  return typeof value === "string" && Object.hasOwn(roleBundles, value);
}

export function isDelegableRole(value: unknown): value is DelegableRole {
  return value === "membership_admin" || value === "activity_admin";
}
