import type { components } from "../../../backend/api/openapi.generated";
import type { MessageKey } from "../../i18n";
import type { InvitationIntent } from "./invitation-intent";
import { confirmedCreation, type InvitationCreated, invitationsPath } from "./invitation-records";
import { SensitiveChange } from "./member-change";
import { MemberFailure, type MemberResult, type StepUpMethod } from "./member-step-up";

export type InvitationResult = MemberResult | "expired";

export function invitationMessage(
  result: InvitationResult,
  kind: InvitationIntent["kind"],
): MessageKey {
  switch (result) {
    case "saved":
      return kind === "create" ? "adminInvitations.saved" : "adminInvitations.revoked";
    case "conflict":
      return kind === "create" ? "adminInvitations.conflict" : "adminInvitations.revokeConflict";
    case "uncertain":
      return kind === "create" ? "adminInvitations.uncertain" : "adminInvitations.revokeUncertain";
    case "expired":
    case "sessionChanged":
    case "invalidChange":
    case "notFound":
      return `adminInvitations.${result}`;
    default:
      return `adminMembers.${result}`;
  }
}

export class InvitationChange extends SensitiveChange<InvitationIntent, InvitationCreated> {
  protected run(method: StepUpMethod) {
    const { intent } = this;
    const scope = { path: invitationsPath, target: intent.target };
    return this.withProof(scope, method, async (step_up_id) => {
      if (intent.kind === "revoke") {
        const { invitation_id, reason } = intent.target;
        const body = {
          reason,
          step_up_id,
        } satisfies components["schemas"]["InvitationRevokeRequest"];
        await this.write("DELETE", `${invitationsPath}/${invitation_id}`, body);
        return "saved" as const;
      }
      const body = {
        ...intent.target,
        step_up_id,
      } satisfies components["schemas"]["InvitationCreateRequest"];
      const raw = await this.write("POST", invitationsPath, body);
      const result = confirmedCreation(raw, intent.actor, intent.target);
      if (!result) throw new MemberFailure("uncertain");
      return result;
    });
  }
}
