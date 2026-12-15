import type { components } from "../../../backend/api/openapi.generated";
import type { Translator } from "../../i18n";
import type { Role } from "../authorization/client";
import {
  isRoleBundle,
  type RolePreset,
  roleBundles,
  rolePresets,
} from "../authorization/role-presets";
import { departments } from "./member-records";

type Schema = components["schemas"];
export interface InvitationPreset {
  account_type: Schema["InvitationAccountType"];
  department_slugs: Schema["InvitationDepartments"];
  role_preset: Schema["InvitationRolePreset"];
}
type RecordedPreset = Pick<
  Schema["AdminInvitation"],
  "account_type" | "department_slugs" | "roles"
>;

const grants = {
  membership_admin: ["membership_admin"],
  activity_admin: ["activity_admin"],
  ...roleBundles,
} as const satisfies Record<RolePreset, readonly Role[]>;

export function portalPreset(): InvitationPreset {
  return { account_type: "portal", department_slugs: [], role_preset: "none" };
}

// Only an exact, ordered role set can identify the reviewed preset.
// 只有角色及其顺序完全一致时，才能认定为核对过的预设。
export function rolePresetFor(roles: unknown): InvitationPreset["role_preset"] | undefined {
  if (!Array.isArray(roles)) return;
  if (!roles.length) return "none";
  return rolePresets.find((key) => {
    const expected = grants[key];
    return expected.length === roles.length && expected.every((role, i) => role === roles[i]);
  });
}

export function validPreset(
  type: unknown,
  slugs: unknown,
  role: unknown,
): slugs is InvitationPreset["department_slugs"] {
  return (
    Array.isArray(slugs) &&
    (type === "member" || (type === "portal" && !slugs.length && role === "none")) &&
    (role === "none" || rolePresets.some((key) => key === role)) &&
    slugs.length <= departments.length &&
    slugs.every((slug, index) => departments.includes(slug) && slugs.indexOf(slug) === index)
  );
}

export function capturePreset({ account_type, department_slugs, role_preset }: InvitationPreset) {
  const slugs = [...department_slugs].sort();
  Object.freeze(slugs);
  return { account_type, department_slugs: slugs, role_preset };
}

export function describeRoles(t: Translator, role: RolePreset) {
  return grants[role].map((id) => t(`accountPermissions.${id}`)).join(t("adminMembers.separator"));
}

export function describePreset(t: Translator, preset: InvitationPreset | RecordedPreset) {
  const type = t(`adminInvitations.type.${preset.account_type}`);
  if (preset.account_type === "portal") return type;
  const names = preset.department_slugs.map((slug) => t(`adminMembers.department.${slug}`));
  const member = `${type} · ${names.join(t("adminMembers.separator")) || t("adminMembers.noDepartments")}`;
  const role = "roles" in preset ? rolePresetFor(preset.roles) : preset.role_preset;
  if (!role) return t("adminInvitations.invalid.preset");
  if (role === "none") return member;
  const name = t(`accountPermissions.${role}`);
  const label = isRoleBundle(role)
    ? t("adminInvitations.bundle", { name, roles: describeRoles(t, role) })
    : name;
  return `${member} · ${label}`;
}
