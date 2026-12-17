import type { components } from "../../../backend/api/openapi.generated";

type Schemas = components["schemas"];

export type ActivityCategory = Schemas["ActivityCategory"];
export type ActivityCategoryInput = Schemas["ActivityCategoryInput"];
export type ActivityCategoryPreset = Schemas["ActivityCategoryPreset"];
export type ActivityFormat = Schemas["ActivityFormat"];
export type ActivityVisibility = Schemas["ActivityVisibility"];
export type ActivityEligibility = Schemas["ActivityEligibility"];
export type ActivityOnlineAccessPolicy = Schemas["ActivityOnlineAccessPolicy"];
export type ActivityStatus = Schemas["ActivityStatus"];
export type RegistrationStatus = Schemas["RegistrationStatus"];
export type CheckpointKind = Schemas["CheckpointKind"];
export type PulseSessionStatus = Schemas["PulseSessionStatus"];
export type AttendanceMethod = Schemas["AttendanceMethod"];
export type ActivitySummary = Schemas["ActivitySummary"];
export type ActivityDetail = Schemas["ActivityDetail"];
export type ActivityInput = Schemas["ActivityInput"];
export type ActivityUpdateInput = Schemas["ActivityUpdateInput"];
export type ActivityCheckpoint = Schemas["ActivityCheckpoint"];
export type ActivityCheckpointInput = Schemas["ActivityCheckpointInput"];
export type CheckpointSettings = Pick<
  ActivityCheckpoint,
  "kind" | "title" | "required_for_completion" | "require_passkey" | "rotation_seconds"
>;

export function checkpointHasHistory(checkpoint: ActivityCheckpoint) {
  return checkpoint.has_history || !!checkpoint.session_status;
}

export type CheckpointMark = Schemas["CheckpointMark"];
export type ActivityOrganizer = Schemas["ActivityOrganizer"];
export type ActivityRegistration = Schemas["ActivityRegistration"];
export type AdminActivityRegistration = Schemas["AdminActivityRegistration"];
export type AttendanceRecord = Schemas["AttendanceRecord"];
export type PulseSession = Schemas["PulseSession"];
export type PulseLiveChallenge = Schemas["PulseLiveChallenge"];
export type PulseStats = Schemas["PulseStats"];
export type PulseConsoleState = Schemas["PulseConsoleState"];
export type PulseDisplayState = Schemas["PulseDisplayState"];
export type PulseScanContext = Schemas["PulseScanContext"];
export type ActivityPass = Schemas["ActivityPass"];
export type PassportItem = Schemas["PassportItem"];
export type PassportSummary = Schemas["PassportSummary"];
export type ActivityAuditEvent = Schemas["ActivityAuditEvent"];
export type ActivityStepUpPurpose = Schemas["ActivityStepUpRequest"]["purpose"];
export type ActivityStepUpTarget = Schemas["ActivityStepUpTarget"];

export const MAX_ACTIVITY_CATEGORIES = 12;

export const ACTIVITY_FORMATS: readonly ActivityFormat[] = ["offline", "online", "hybrid"];

export const ACTIVITY_VISIBILITIES: readonly ActivityVisibility[] = [
  "public",
  "authenticated",
  "member",
];

export const ACTIVITY_ELIGIBILITIES: readonly ActivityEligibility[] = [
  "active_member",
  "authenticated",
];

export const ACTIVITY_ONLINE_POLICIES: readonly ActivityOnlineAccessPolicy[] = [
  "registered",
  "authenticated",
  "public",
];

export const ACTIVITY_ERROR_KEYS = {
  activity_not_found: "activity.notFound",
  invalid_request: "activity.error.invalid_request",
  not_eligible: "activity.error.not_eligible",
  registration_closed: "activity.error.registration_closed",
  activity_full: "activity.error.activity_full",
  already_checked_in: "activity.error.already_checked_in",
  checkpoint_has_history: "activity.error.checkpoint_has_history",
  checkpoint_session_active: "activity.error.checkpoint_session_active",
  last_checkpoint: "activity.error.last_checkpoint",
  invalid_or_expired_challenge: "activity.error.invalid_or_expired_challenge",
  passkey_required: "activity.error.passkey_required",
  version_conflict: "activity.error.version_conflict",
  activity_conflict: "activity.error.activity_conflict",
  invalid_or_expired_step_up: "activity.error.invalid_or_expired_step_up",
  recent_otp_required: "activity.error.recent_otp_required",
  rate_limited: "activity.error.rate_limited",
  projection_expired: "activity.error.projection_expired",
  projection_revoked: "activity.error.projection_revoked",
  permission_denied: "activity.error.permission_denied",
  authentication_required: "activity.error.authentication_required",
  service_unavailable: "activity.error.service_unavailable",
} as const;

export type ActivityErrorCode = keyof typeof ACTIVITY_ERROR_KEYS;

export type ConflictAction =
  | "create"
  | "edit"
  | "publish"
  | "complete"
  | "cancel"
  | "archive"
  | "register"
  | "withdraw"
  | "roster"
  | "checkpoint"
  | "org_add"
  | "org_revoke"
  | "open"
  | "pause"
  | "resume"
  | "close"
  | "projection";

export function activityErrorKey(code: string | undefined, action?: ConflictAction) {
  if (code === "activity_conflict" && action) return `activity.conflict.${action}` as const;
  if (code === "not_eligible" && action === "org_add") return "activity.admin.organizerIneligible";
  if (code === "not_eligible" && action === "roster") return "activity.admin.participantIneligible";
  if (code === "activity_not_found" && action === "checkpoint")
    return "activity.admin.checkpointNotFound";
  if (code === "activity_not_found" && action === "org_add") return "activity.admin.userNotFound";
  if (code === "activity_not_found" && action === "org_revoke")
    return "activity.conflict.org_revoke";
  if (
    code === "activity_not_found" &&
    (action === "close" || action === "pause" || action === "resume")
  ) {
    return "activity.conflict.close";
  }
  if (code && Object.hasOwn(ACTIVITY_ERROR_KEYS, code)) {
    return ACTIVITY_ERROR_KEYS[code as ActivityErrorCode];
  }
  return ACTIVITY_ERROR_KEYS.service_unavailable;
}

export function statusBadgeVariant(status: ActivityStatus) {
  switch (status) {
    case "published":
      return "success" as const;
    case "completed":
      return "info" as const;
    case "cancelled":
      return "danger" as const;
    default:
      return "neutral" as const;
  }
}

export function registrationBadgeVariant(status: RegistrationStatus) {
  switch (status) {
    case "registered":
      return "success" as const;
    case "waitlisted":
      return "warning" as const;
    case "rejected":
      return "danger" as const;
    default:
      return "neutral" as const;
  }
}

export function formatDateRange(startISO: string, endISO: string, locale: string): string {
  const start = new Date(startISO);
  const end = new Date(endISO);
  if (!Number.isFinite(start.getTime()) || !Number.isFinite(end.getTime())) return "";
  const dateFmt = new Intl.DateTimeFormat(locale, {
    year: "numeric",
    month: "short",
    day: "numeric",
    weekday: "short",
  });
  const timeFmt = new Intl.DateTimeFormat(locale, { hour: "2-digit", minute: "2-digit" });
  const sameDay =
    start.getFullYear() === end.getFullYear() &&
    start.getMonth() === end.getMonth() &&
    start.getDate() === end.getDate();
  if (sameDay) return `${dateFmt.format(start)} ${timeFmt.format(start)} – ${timeFmt.format(end)}`;
  return `${dateFmt.format(start)} ${timeFmt.format(start)} – ${dateFmt.format(end)} ${timeFmt.format(end)}`;
}

export function formatDateTime(iso: string | null | undefined, locale: string): string {
  if (!iso) return "—";
  const d = new Date(iso);
  if (!Number.isFinite(d.getTime())) return "—";
  return new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeStyle: "short" }).format(d);
}
