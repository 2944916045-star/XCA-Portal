import { isUUID } from "../../utils/uuid";
import { validAdminReason } from "../authorization/reason";
import { type Department, departments, type MemberSummary, type Status } from "./member-records";

export const nextStatuses: Record<MemberSummary["membership_status"], readonly Status[]> = {
  none: ["pending"],
  pending: ["active", "left"],
  active: ["suspended", "left"],
  suspended: ["active", "left"],
  left: ["pending"],
};

export function departmentOptions(member: MemberSummary): readonly Department[] {
  if (member.membership_status === "active") return departments;
  return member.membership_status === "suspended" ? member.department_slugs : [];
}

export type MemberDraft =
  | { kind: "status"; status: Status }
  | { kind: "departments"; departments: readonly Department[] };

interface Review {
  readonly actor: string;
  readonly id: string;
  readonly name: string;
  readonly version: number;
  readonly reason: string;
  readonly previousStatus: MemberSummary["membership_status"];
  readonly previousDepartments: readonly Department[];
}
export type MemberIntent = Review &
  (
    | { readonly kind: "status"; readonly status: Status }
    | { readonly kind: "departments"; readonly departments: readonly Department[] }
  );

export function canReviewMemberChange(
  actor: string,
  member: MemberSummary,
  draft: MemberDraft,
  reason: string,
) {
  if (
    !isUUID(actor) ||
    !isUUID(member.user_id) ||
    actor === member.user_id ||
    !validAdminReason(reason)
  )
    return false;
  if (draft.kind === "status") return nextStatuses[member.membership_status].includes(draft.status);
  const allowed = departmentOptions(member);
  const selected = draft.departments;
  if (
    !allowed.length ||
    !selected.every((v, i) => allowed.includes(v) && selected.indexOf(v) === i)
  )
    return false;
  return (
    selected.length !== member.department_slugs.length ||
    selected.some((v) => !member.department_slugs.includes(v))
  );
}

export function captureMemberIntent(
  actor: string,
  member: MemberSummary,
  draft: MemberDraft,
  inputReason: string,
): MemberIntent | undefined {
  if (!canReviewMemberChange(actor, member, draft, inputReason)) return;
  const reason = inputReason.trim();
  const base: Review = {
    actor,
    id: member.user_id,
    name: member.display_name,
    version: member.version,
    reason,
    previousStatus: member.membership_status,
    previousDepartments: Object.freeze([...member.department_slugs]),
  };
  return draft.kind === "status"
    ? Object.freeze({ ...base, kind: "status", status: draft.status })
    : Object.freeze({
        ...base,
        kind: "departments",
        departments: Object.freeze([...draft.departments]),
      });
}
