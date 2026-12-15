import type { components } from "../../../backend/api/openapi.generated";
import type { PasskeyAssertionCredential } from "../auth/passkey/browser";
import { type Fetcher, type HttpResponse, send } from "../auth/session/http";
import { record } from "../authorization/assignment-records";

type Schema = components["schemas"];
export type StepUpMethod = Schema["MemberStepUpRequest"]["method"];
export type MemberResult =
  | "saved"
  | "uncertain"
  | "cancelled"
  | "sessionChanged"
  | "signIn"
  | "denied"
  | "recentOtpRequired"
  | "conflict"
  | "notFound"
  | "invalidProof"
  | "invalidChange"
  | "limited"
  | "unavailable"
  | "coordinationUnavailable"
  | "passkeyUnavailable"
  | "alreadySubmitted";

export class MemberFailure extends Error {
  constructor(readonly result: MemberResult) {
    super(result);
  }
}

function proofId(value: unknown): value is string {
  return typeof value === "string" && /^[A-Za-z0-9_-]{42}[AEIMQUYcgkosw048]$/.test(value);
}

export function ensureStatus(reply: HttpResponse, expected: number, writing = false) {
  if (reply?.response.status === expected) return;
  const body = reply?.body;
  const code = record(body) && record(body.error) ? body.error.code : undefined;
  switch (reply?.response.status) {
    case 401:
      throw new MemberFailure("signIn");
    case 403:
      if (code === "passkey_required") throw new MemberFailure("passkeyUnavailable");
      if (code === "recent_otp_required") throw new MemberFailure("recentOtpRequired");
      throw new MemberFailure(code === "invalid_request" ? "invalidChange" : "denied");
    case 404:
      throw new MemberFailure("notFound");
    case 409:
      throw new MemberFailure("conflict");
    case 429:
      throw new MemberFailure("limited");
    case 400:
    case 413:
    case 415:
      throw new MemberFailure(
        code === "invalid_or_expired_step_up" ? "invalidProof" : "invalidChange",
      );
    default:
      throw new MemberFailure(writing ? "uncertain" : "unavailable");
  }
}

type Options = Schema["MemberStepUpRequest"] | Schema["InvitationStepUpRequest"];
type Verification = Schema["MemberStepUpVerification"] | Schema["InvitationStepUpVerification"];

export interface StepUpScope {
  path: string;
  target: Options["target"];
}

export async function stepUpOptions(
  request: Fetcher,
  { path, target }: StepUpScope,
  method: StepUpMethod,
  signal: AbortSignal,
) {
  const body = { target, method } satisfies Pick<Options, keyof Options>;
  const reply = await send(request, `${path}/step-up/options`, body, signal, 12_000);
  ensureStatus(reply, 200);
  const data = reply?.body;
  if (record(data)) {
    if (method === "email_otp" && Object.keys(data).length === 1 && proofId(data.step_up_id))
      return { method, proof: data.step_up_id } as const;
    const key = data.publicKey;
    if (
      method === "passkey" &&
      Object.keys(data).length === 2 &&
      proofId(data.flow_id) &&
      record(key) &&
      typeof key.rpId === "string" &&
      key.rpId.length > 0 &&
      key.userVerification === "required" &&
      typeof key.challenge === "string" &&
      /^[A-Za-z0-9_-]+$/.test(key.challenge)
    )
      return { method, flow: data.flow_id, key } as const;
  }
  throw new MemberFailure("unavailable");
}

export async function verifyStepUp(
  request: Fetcher,
  { path, target }: StepUpScope,
  flow: string,
  credential: PasskeyAssertionCredential,
  signal: AbortSignal,
) {
  const body = {
    target,
    flow_id: flow,
    credential,
  } satisfies Pick<Verification, keyof Verification>;
  ensureStatus(await send(request, `${path}/step-up/verify`, body, signal, 12_000), 204);
}
