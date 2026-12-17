import type { components } from "../../../../backend/api/openapi.generated";
import { deferred } from "../../../utils/deferred";
import { isUUID } from "../../../utils/uuid";

export type AuthIdentity = components["schemas"]["Identity"];
export type AuthErrorCode =
  | "invalid_request"
  | "invalid_or_expired_code"
  | "already_authenticated"
  | "rate_limited"
  | "service_unavailable"
  | "write_coordination_unavailable";
export type AuthFailure = { ok: false; code: AuthErrorCode; retryAfterSeconds?: number };
export type AuthResult<T> = { ok: true; value: T } | AuthFailure;
export type PasskeyAuthErrorCode =
  | AuthErrorCode
  | "invalid_or_expired_authentication"
  | "operation_abandoned";
export type PasskeyAuthResult<T> =
  | { ok: true; value: T }
  | { ok: false; code: PasskeyAuthErrorCode; retryAfterSeconds?: number };
export type Fetcher = (input: string, init?: RequestInit) => Promise<Response>;

export type HttpResponse = { response: Response; body: unknown } | null;

export async function requestWithTimeout<T>(
  signal: AbortSignal | undefined,
  timeoutMs: number,
  request: (signal: AbortSignal) => Promise<T>,
): Promise<T> {
  if (signal?.aborted) throw new DOMException("Aborted", "AbortError");
  const controller = new AbortController();
  const { promise: interrupted, reject } = deferred<never>();
  const cancel = () => {
    controller.abort();
    reject(new DOMException("Aborted", "AbortError"));
  };
  signal?.addEventListener("abort", cancel, { once: true });
  const timer = setTimeout(() => {
    controller.abort();
    reject(new Error("Request timed out"));
  }, timeoutMs);
  try {
    return await Promise.race([request(controller.signal), interrupted]);
  } finally {
    clearTimeout(timer);
    signal?.removeEventListener("abort", cancel);
  }
}

export async function send(
  fetcher: Fetcher,
  path: string,
  body: object | undefined,
  signal: AbortSignal | undefined,
  timeoutMs: number,
  extraHeaders?: Record<string, string>,
): Promise<HttpResponse> {
  try {
    return await requestWithTimeout(signal, timeoutMs, async (requestSignal) => {
      const response = await fetcher(path, {
        method: body === undefined ? "GET" : "POST",
        credentials: "same-origin",
        referrerPolicy: "origin",
        cache: "no-store",
        signal: requestSignal,
        ...(body === undefined
          ? {}
          : {
              headers: { "Content-Type": "application/json", ...extraHeaders },
              body: JSON.stringify(body),
            }),
      });
      const parsed: unknown = response.status === 204 ? null : await response.json();
      return { response, body: parsed };
    });
  } catch {
    if (signal?.aborted) throw new DOMException("Aborted", "AbortError");
    return null;
  }
}

function record(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

export function identityFrom(value: unknown): AuthIdentity | null | undefined {
  if (value === null) return null;
  if (
    !record(value) ||
    !isUUID(value.user_id) ||
    typeof value.user !== "string" ||
    !value.user ||
    value.user.length > 128 ||
    typeof value.label !== "string" ||
    !value.label ||
    (value.profile_setup_required !== undefined &&
      typeof value.profile_setup_required !== "boolean")
  )
    return undefined;
  let codePoints = 0;
  for (const _character of value.label) {
    if (++codePoints > 128) return undefined;
  }
  return {
    user_id: value.user_id,
    user: value.user,
    label: value.label,
    ...(value.profile_setup_required ? { profile_setup_required: true } : {}),
  };
}

export function sessionFrom(result: HttpResponse): AuthIdentity | null | undefined {
  if (result?.response.status !== 200 || !record(result.body)) return undefined;
  return identityFrom(result.body.identity);
}

export function acceptedFrom(
  value: unknown,
): components["schemas"]["EmailCodeAccepted"] | undefined {
  if (
    !record(value) ||
    typeof value.flow_id !== "string" ||
    !/^[A-Za-z0-9_-]{32,128}$/.test(value.flow_id) ||
    typeof value.expires_at !== "string" ||
    !Number.isFinite(Date.parse(value.expires_at))
  )
    return undefined;
  return { flow_id: value.flow_id, expires_at: value.expires_at };
}

export function failure(
  result: HttpResponse,
  operation: "request" | "verify" | "session" | "logout",
): AuthFailure {
  if (!result || !record(result.body) || !record(result.body.error))
    return { ok: false, code: "service_unavailable" };
  const { status, headers } = result.response;
  const code = result.body.error.code;
  const invalidStatuses = operation === "session" ? [413] : [400, 403, 413, 415];
  if (invalidStatuses.includes(status) && code === "invalid_request") return { ok: false, code };
  if (status === 409 && code === "already_authenticated") return { ok: false, code };
  if (operation === "verify" && status === 400 && code === "invalid_or_expired_code")
    return { ok: false, code };
  if (operation !== "logout" && status === 429 && code === "rate_limited") {
    const seconds = retryAfter(headers);
    return seconds && Number.isSafeInteger(seconds)
      ? { ok: false, code, retryAfterSeconds: seconds }
      : { ok: false, code };
  }
  return { ok: false, code: "service_unavailable" };
}

export function passkeyFailure(
  result: HttpResponse,
): Extract<PasskeyAuthResult<never>, { ok: false }> {
  if (!result || !record(result.body) || !record(result.body.error))
    return { ok: false, code: "service_unavailable" };
  const { status, headers } = result.response;
  const code = result.body.error.code;
  if (status === 400 && code === "invalid_request") return { ok: false, code };
  if (status === 400 && code === "invalid_or_expired_authentication") return { ok: false, code };
  if (status === 409 && code === "already_authenticated") return { ok: false, code };
  if (status === 409 && code === "operation_abandoned") return { ok: false, code };
  if (status === 429 && code === "rate_limited") {
    const seconds = retryAfter(headers);
    return seconds && Number.isSafeInteger(seconds)
      ? { ok: false, code, retryAfterSeconds: seconds }
      : { ok: false, code };
  }
  return { ok: false, code: "service_unavailable" };
}

export function retryAfter(headers: Headers, now = Date.now()): number | undefined {
  const value = headers.get("Retry-After")?.trim();
  if (!value) return undefined;
  const seconds = /^\d+$/.test(value) ? Number(value) : Math.ceil((Date.parse(value) - now) / 1000);
  return Number.isSafeInteger(seconds) && seconds > 0 ? seconds : undefined;
}

export type AcceptedCode = components["schemas"]["EmailCodeAccepted"] & {
  retryAfterSeconds?: number;
};

export async function sendCode(
  fetcher: Fetcher,
  input: components["schemas"]["EmailCodeRequest"],
  signal: AbortSignal | undefined,
  timeoutMs: number,
): Promise<AuthResult<AcceptedCode>> {
  const response = await send(fetcher, "/api/v1/auth/email/code", input, signal, timeoutMs);
  const accepted = response?.response.status === 202 ? acceptedFrom(response.body) : undefined;
  if (!accepted || !response) return failure(response, "request");
  const seconds = retryAfter(response.response.headers);
  return {
    ok: true,
    value: { ...accepted, ...(seconds === undefined ? {} : { retryAfterSeconds: seconds }) },
  };
}
