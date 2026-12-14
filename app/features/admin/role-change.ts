import type { MessageKey } from "../../i18n";
import type { DelegableRole } from "../authorization/assignment-records";
import type { AssignmentCode } from "../authorization/assignment-step-up";
import type { AssignmentRequest } from "../authorization/assignments";

export type RoleSelection =
  | { action: "grant"; userId: string; role?: DelegableRole; login: string; name: string }
  | { action: "revoke"; userId: string; role?: DelegableRole; assignmentId: string };

export function roleIntent(target: RoleSelection, reason: string): AssignmentRequest {
  return target.action === "grant"
    ? { action: "grant", userId: target.userId, role: target.role, reason }
    : {
        action: "revoke",
        userId: target.userId,
        role: target.role,
        assignmentId: target.assignmentId,
        reason,
      };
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
  permission_denied: "adminRoles.error.denied",
  assignment_not_found: "adminRoles.error.stale",
  assignment_conflict: "adminRoles.error.stale",
  rate_limited: "adminRoles.error.rate",
  service_unavailable: "adminRoles.error.unavailable",
} as const satisfies Record<AssignmentCode, MessageKey>;
