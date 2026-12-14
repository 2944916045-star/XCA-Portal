import { createPasskeyBrowser, type PasskeyAssertionCredential } from "../auth/passkey/browser";
import { type HttpResponse, retryAfter } from "../auth/session/http";
import { currentRequest, guarded, post, type RequestContext, record } from "./interaction";

type Otp = { flow_id: string; code: string };
type Proof = Otp | { flow_id: string; credential: PasskeyAssertionCredential };
type Reply = HttpResponse | "blocked" | "invalid" | "failed";
type Failure =
  | "blocked"
  | "invalid"
  | "auth.unavailable"
  | "auth.invalidCode"
  | "oidc.passkeyCancelled"
  | "oidc.passkeyUnavailable"
  | "oidc.passkeyFailed"
  | { retry: number | undefined };

function failure(reply: Reply, invalidProof?: "auth.invalidCode" | "oidc.passkeyFailed"): Failure {
  if (reply === "invalid" || reply === "blocked") return reply;
  if (!reply || reply === "failed") return "auth.unavailable";
  const { status, headers } = reply.response;
  if (status === 409 || status === 401) return "invalid";
  if (status === 400 && invalidProof) return invalidProof;
  if (status === 429) return { retry: retryAfter(headers) };
  return "auth.unavailable";
}

function flowId(value: unknown): value is string {
  return typeof value === "string" && /^[A-Za-z0-9_-]{32,128}$/.test(value);
}

async function verify(
  context: RequestContext,
  proof: Proof,
  signal: AbortSignal,
): Promise<Failure | "verified"> {
  const otp = "code" in proof;
  const reply = await guarded(context, signal, () =>
    post(otp ? "reauth/otp/verify" : "reauth/passkey/verify", context, signal, proof),
  );
  if (typeof reply !== "string" && reply?.response.status === 204) return "verified";
  return failure(reply, otp ? "auth.invalidCode" : "oidc.passkeyFailed");
}

export async function requestOtp(
  context: RequestContext,
  signal: AbortSignal,
): Promise<Failure | { flowId: string; resend: number }> {
  const reply = await guarded(context, signal, () => post("reauth/otp/request", context, signal));
  if (typeof reply === "string" || reply?.response.status !== 200) return failure(reply);
  if (!record(reply.body)) return "auth.unavailable";
  const { flow_id, retry_after_seconds } = reply.body;
  if (
    !flowId(flow_id) ||
    typeof retry_after_seconds !== "number" ||
    !Number.isSafeInteger(retry_after_seconds) ||
    retry_after_seconds < 0
  )
    return "auth.unavailable";
  return { flowId: flow_id, resend: retry_after_seconds };
}

export async function reauthenticate(
  context: RequestContext,
  signal: AbortSignal,
  otp?: Otp,
): Promise<Failure | "verified"> {
  if (otp) return verify(context, otp, signal);
  const browser = createPasskeyBrowser();
  if (!browser.supported()) return "oidc.passkeyUnavailable";
  const reply = await guarded(context, signal, () =>
    post("reauth/passkey/options", context, signal),
  );
  if (typeof reply === "string" || reply?.response.status !== 200) return failure(reply);
  if (!record(reply.body)) return "auth.unavailable";
  const { flow_id, publicKey } = reply.body;
  if (
    !flowId(flow_id) ||
    !record(publicKey) ||
    publicKey.userVerification !== "required" ||
    typeof publicKey.rpId !== "string" ||
    !publicKey.rpId
  )
    return "auth.unavailable";
  signal.throwIfAborted();
  if (currentRequest("authorize") !== context.request) return "invalid";
  // Release the identity write lock for the browser prompt and check the session again before verification.
  // 浏览器等待确认期间不占用身份写锁，提交验证前再次核对会话。
  const assertion = await browser.get(publicKey, signal);
  signal.throwIfAborted();
  if (!assertion.ok)
    return assertion.code === "cancelled" ? "oidc.passkeyCancelled" : "oidc.passkeyUnavailable";
  return verify(context, { flow_id, credential: assertion.value }, signal);
}
