import type { MessageKey } from "../../i18n";
import type { AssignmentCode } from "../authorization/assignment-step-up";
import type { AssignmentRequest } from "../authorization/assignments";
import { type DelegableRole, isRoleBundle, type RolePreset } from "../authorization/role-presets";

export type RoleSelection =
  | { action: "grant"; userId: string; preset: RolePreset; login: string; name: string }
  | { action: "revoke"; userId: string; role: DelegableRole; assignmentId: string };

export function roleIntent(target: RoleSelection, reason: string): AssignmentRequest {
  if (target.action === "revoke") return { ...target, reason };
  const { userId, preset } = target;
  return isRoleBundle(preset)
    ? { action: "grant", userId, bundle: preset, reason }
    : { action: "grant", userId, role: preset, reason };
}

export const assignmentErrors = {
  unsupported: "adminRoles.error.unsupported",
  cancelled: "adminRoles.error.cancelled",
  invalid: "adminRoles.error.passkey",
  security: "adminRoles.error.passkey",
  network: "adminRoles.error.unavailable",
  already_submitted: "adminRoles.error.stale",
  busy: "adminRoles.error.busy",
  authentication_required: "adminRoles.error.session",
  session_changed: "adminRoles.error.session",
  write_coordination_unavailable: "adminRoles.error.coordination",
  invalid_request: "adminRoles.error.invalid",
  invalid_or_expired_step_up: "adminRoles.error.expired",
  recent_otp_required: "adminRoles.error.recentOtp",
  passkey_required: "adminRoles.error.passkeyRequired",
  permission_denied: "adminRoles.error.denied",
  assignment_not_found: "adminRoles.error.stale",
  assignment_conflict: "adminRoles.error.stale",
  rate_limited: "adminRoles.error.rate",
  service_unavailable: "adminRoles.error.unavailable",
} as const satisfies Record<AssignmentCode, MessageKey>;
