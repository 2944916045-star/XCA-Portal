import type { components } from "../../../backend/api/openapi.generated";
import type { MessageKey } from "../../i18n";
import { record } from "../authorization/assignment-records";
import { type InvitationIntent, invitationScope } from "./invitation-intent";
import {
  confirmedBatch,
  confirmedCreation,
  type InvitationCreated,
  invitationsPath,
} from "./invitation-records";
import { SensitiveChange } from "./member-change";
import { MemberFailure, type MemberResult, type StepUpMethod } from "./member-step-up";

export type InvitationResult = MemberResult | "expired";

export function invitationMessage(
  result: InvitationResult,
  kind: InvitationIntent["kind"],
): MessageKey {
  switch (result) {
    case "saved":
      return kind === "revoke" ? "adminInvitations.revoked" : "adminInvitations.saved";
    case "conflict":
      return kind === "revoke" ? "adminInvitations.revokeConflict" : "adminInvitations.conflict";
    case "uncertain":
      return kind === "revoke" ? "adminInvitations.revokeUncertain" : "adminInvitations.uncertain";
    case "expired":
    case "passkeyUnavailable":
    case "sessionChanged":
    case "invalidChange":
    case "notFound":
      return `adminInvitations.${result}`;
    default:
      return `adminMembers.${result}`;
  }
}

export class InvitationChange extends SensitiveChange<
  InvitationIntent,
  InvitationCreated | InvitationCreated[]
> {
  conflictLine?: number;
  protected run(method: StepUpMethod) {
    const { intent } = this;
    if (method !== "passkey" && invitationScope(intent) === "full")
      throw new MemberFailure("invalidChange");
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
      if (intent.kind === "batch") {
        const body = {
          target: intent.target,
          step_up_id,
        } satisfies components["schemas"]["InvitationBatchRequest"];
        const raw = await this.write("POST", `${invitationsPath}/batch`, body, (data) => {
          if (!record(data) || !record(data.error) || data.error.code !== "invitation_conflict")
            return;
          const position = data.error.position;
          if (typeof position === "number" && Number.isInteger(position))
            this.conflictLine = intent.lines[position - 1];
        });
        const result = confirmedBatch(raw, intent.actor, intent.target);
        if (!result) throw new MemberFailure("uncertain");
        return result;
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
