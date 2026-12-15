import type { components } from "../../../backend/api/openapi.generated";
import type { PasskeyBrowserFailure } from "../auth/passkey/browser";
import { type Fetcher, type HttpResponse, send } from "../auth/session/http";
import { type AssignmentRequest, record } from "./assignment-records";

type Schema = components["schemas"];
export type StepUpMethod = Schema["RBACStepUpRequest"]["method"];
export type BoundIntent =
  | { purpose: "rbac_grant"; target: Schema["RBACGrantTarget"] }
  | { purpose: "rbac_bundle"; target: Schema["RBACBundleGrantTarget"] }
  | { purpose: "rbac_revoke"; target: Schema["RBACRevokeTarget"] };
export type AssignmentCode =
  | PasskeyBrowserFailure
  | "already_submitted"
  | "busy"
  | "authentication_required"
  | "session_changed"
  | "write_coordination_unavailable"
  | "invalid_request"
  | "invalid_or_expired_step_up"
  | "recent_otp_required"
  | "passkey_required"
  | "permission_denied"
  | "assignment_not_found"
  | "assignment_conflict"
  | "rate_limited"
  | "service_unavailable";

export class AssignmentFailure extends Error {
  constructor(readonly code: AssignmentCode) {
    super(code);
  }
}

export function rejection(reply: HttpResponse): AssignmentFailure | undefined {
  if (!reply || !record(reply.body) || !record(reply.body.error)) return;
  const code = reply.body.error.code;
  switch (reply.response.status) {
    case 400:
      if (code === "invalid_request" || code === "invalid_or_expired_step_up")
        return new AssignmentFailure(code);
      break;
    case 401:
      if (code === "authentication_required") return new AssignmentFailure(code);
      break;
    case 403:
      if (
        code === "permission_denied" ||
        code === "recent_otp_required" ||
        code === "passkey_required" ||
        code === "invalid_request"
      )
        return new AssignmentFailure(code);
      break;
    case 404:
      if (code === "assignment_not_found") return new AssignmentFailure(code);
      break;
    case 409:
      if (code === "assignment_conflict") return new AssignmentFailure(code);
      break;
    case 413:
    case 415:
      if (code === "invalid_request") return new AssignmentFailure(code);
      break;
    case 429:
      if (code === "rate_limited") return new AssignmentFailure(code);
  }
}

export function boundIntent(input: AssignmentRequest): BoundIntent {
  if (input.bundle)
    return {
      purpose: "rbac_bundle",
      target: { user_id: input.userId, bundle: input.bundle, scope: "global" },
    };
  return input.action === "grant"
    ? {
        purpose: "rbac_grant",
        target: {
          user_id: input.userId,
          role: input.role ?? "membership_admin",
          scope: "global",
        },
      }
    : { purpose: "rbac_revoke", target: { assignment_id: input.assignmentId } };
}

function isProof(value: unknown): value is string {
  return typeof value === "string" && /^[A-Za-z0-9_-]{43}$/.test(value);
}

export async function assignmentOptions(
  fetcher: Fetcher,
  intent: BoundIntent,
  method: StepUpMethod,
  signal: AbortSignal,
) {
  if (
    intent.purpose === "rbac_bundle" &&
    intent.target.bundle === "full_admin" &&
    method !== "passkey"
  )
    throw new AssignmentFailure("invalid_request");
  const reply = await send(
    fetcher,
    "/api/v1/rbac/step-up/options",
    { ...intent, method } satisfies Schema["RBACStepUpRequest"],
    signal,
    12_000,
  );
  if (reply?.response.status === 200 && record(reply.body)) {
    const { step_up_id, flow_id, publicKey } = reply.body;
    if (method === "email_otp" && isProof(step_up_id) && Object.keys(reply.body).length === 1)
      return { method, proof: step_up_id } as const;
    if (
      method === "passkey" &&
      isProof(flow_id) &&
      Object.keys(reply.body).length === 2 &&
      record(publicKey) &&
      typeof publicKey.rpId === "string" &&
      publicKey.rpId.length > 0 &&
      publicKey.userVerification === "required" &&
      typeof publicKey.challenge === "string" &&
      /^[A-Za-z0-9_-]+$/.test(publicKey.challenge)
    )
      return { method, flowId: flow_id, publicKey } as const;
  }
  throw rejection(reply) ?? new AssignmentFailure("service_unavailable");
}

export async function verifyAssignment(
  fetcher: Fetcher,
  intent: BoundIntent,
  flowId: string,
  credential: Schema["PasskeyAssertionCredential"],
  signal: AbortSignal,
) {
  const reply = await send(
    fetcher,
    "/api/v1/rbac/step-up/verify",
    { ...intent, flow_id: flowId, credential } satisfies Schema["RBACStepUpVerification"],
    signal,
    12_000,
  );
  if (reply?.response.status !== 204)
    throw rejection(reply) ?? new AssignmentFailure("service_unavailable");
}
