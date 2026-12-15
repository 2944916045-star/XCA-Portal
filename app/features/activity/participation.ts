import type { MessageKey } from "~/i18n";
import type { ActivityDetail, PulseScanContext } from "./types";

type RegistrationFacts = Pick<
  ActivityDetail,
  | "status"
  | "registration_open"
  | "registration_opens_at"
  | "ends_at"
  | "eligible_for_register"
  | "my_registration_status"
  | "capacity"
  | "registered_count"
  | "waitlist_enabled"
>;

type RegistrationDecision =
  | { action: "login" | "register" | "waitlist" | "cancel"; reason?: never }
  | { reason: MessageKey; action?: never };

export function registrationAction(
  detail: RegistrationFacts,
  signedIn: boolean,
  now = Date.now(),
): RegistrationDecision {
  if (detail.status !== "published") return { reason: `activity.inactive.${detail.status}` };
  const status = detail.my_registration_status;
  if (signedIn && (status === "registered" || status === "waitlisted")) return { action: "cancel" };
  if (status === "rejected") return { reason: "activity.registrationRejected" };
  // Only the server decides whether registration is open. Dates explain a closed window.
  // 是否开放以服务端为准；本地时间只用于解释关闭原因。
  if (!detail.registration_open) {
    if (now >= Date.parse(detail.ends_at)) return { reason: "activity.registrationClosed" };
    if (detail.registration_opens_at && now < Date.parse(detail.registration_opens_at)) {
      return { reason: "activity.registrationEarly" };
    }
    return { reason: "activity.registrationClosed" };
  }
  if (signedIn && !detail.eligible_for_register) return { reason: "activity.memberRequired" };
  const full = detail.capacity !== null && detail.registered_count >= detail.capacity;
  if (full && !detail.waitlist_enabled) return { reason: "activity.error.activity_full" };
  if (!signedIn) return { action: "login" };
  return { action: full ? "waitlist" : "register" };
}

type CheckInFacts = Pick<
  PulseScanContext,
  | "already_checked_in"
  | "activity_status"
  | "session_status"
  | "authenticated"
  | "eligible"
  | "require_registration"
  | "my_registration_status"
>;

export function checkInBlock(scan: CheckInFacts): MessageKey | undefined {
  if (scan.already_checked_in) return "activity.pulse.alreadyCheckedIn";
  if (scan.activity_status !== "published") return `activity.inactive.${scan.activity_status}`;
  if (scan.session_status === "paused") return "activity.projection.paused";
  if (scan.session_status === "closed") return "activity.pulse.closed";
  if (!scan.authenticated) return "activity.pulse.signinRequired";
  if (scan.require_registration && scan.my_registration_status !== "registered") {
    if (scan.my_registration_status === "waitlisted") return "activity.pulse.waitlisted";
    if (scan.my_registration_status === "rejected") return "activity.registrationRejected";
    if (scan.my_registration_status === "cancelled") return "activity.pulse.registrationCancelled";
    return "activity.pulse.registerFirst";
  }
  if (!scan.eligible) return "activity.pulse.notEligible";
}

export function parsePulseQR(value: string, origin: string) {
  if (!URL.canParse(value)) return;
  const url = new URL(value);
  if (url.origin !== origin || url.username || url.password || url.search) return;
  const slug = /^\/activities\/([a-z0-9]+(?:-[a-z0-9]+)*)\/checkin$/.exec(url.pathname)?.[1];
  const token = /^#pulse=([A-Za-z0-9_-]{43})$/.exec(url.hash)?.[1];
  if (slug && slug.length >= 3 && slug.length <= 80 && token) return { slug, token };
}
