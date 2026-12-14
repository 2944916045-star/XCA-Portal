import { type AuthIdentity, getAuthClient } from "../auth/session/client";
import { identityFrom, send } from "../auth/session/http";

export type InteractionKind = "authorize" | "logout";
export type Scope = "openid" | "profile" | "email";
export type Interaction = AuthIdentity & {
  status: "consent" | "reauth" | "logout";
  client_id: string;
  name: string;
  description: string;
  scopes: Scope[];
};

export type RequestContext = { kind: InteractionKind; request: string; userId: string };
type Decision = "leaving" | "invalid" | "failed" | "blocked";
const handle = /^[A-Za-z0-9_-]{43}$/;

export function interactionPath(kind: InteractionKind) {
  return kind === "authorize" ? "/auth/consent" : "/auth/logout";
}

export function currentRequest(kind: InteractionKind): string | undefined {
  const { pathname, search, hash } = window.location;
  if (search || pathname !== interactionPath(kind)) return;
  const request = hash.slice(1);
  return handle.test(request) ? request : undefined;
}

export function post(
  endpoint:
    | "interaction"
    | "decision"
    | "reauth/passkey/options"
    | "reauth/passkey/verify"
    | "reauth/otp/request"
    | "reauth/otp/verify",
  { request, userId }: RequestContext,
  signal: AbortSignal,
  fields?: object,
) {
  return send(
    (url, init) => fetch(url, { ...init, mode: "same-origin", redirect: "error" }),
    `/api/v1/oidc/${endpoint}`,
    { request, ...fields },
    signal,
    15_000,
    userId ? { "X-XCA-Expected-User": userId } : undefined,
  );
}

export function record(body: unknown): body is Record<string, unknown> {
  return typeof body === "object" && body !== null && !Array.isArray(body);
}

export function validScopes(value: unknown): value is Scope[] {
  return (
    Array.isArray(value) &&
    value.length <= 3 &&
    value.every(
      (scope, index) =>
        (scope === "openid" || scope === "profile" || scope === "email") &&
        value.indexOf(scope) === index,
    )
  );
}

export async function loadInteraction(
  context: RequestContext,
  signal: AbortSignal,
): Promise<Interaction | "login" | "invalid" | "unavailable"> {
  const result = await post("interaction", context, signal, { kind: context.kind });
  if (!result || result.response.status === 429 || result.response.status >= 500)
    return "unavailable";
  const { body, response } = result;
  if (response.status !== 200 || !record(body) || body.user_id !== context.userId) return "invalid";
  const { status, client_id, name, description, scopes } = body;
  if (status === "login" && context.kind === "authorize" && !context.userId) return "login";
  const identity = identityFrom(body);
  if (
    !identity ||
    (status !== "consent" && status !== "reauth" && status !== "logout") ||
    (status === "logout") !== (context.kind === "logout") ||
    typeof client_id !== "string" ||
    !client_id ||
    typeof name !== "string" ||
    !name.trim() ||
    typeof description !== "string" ||
    !validScopes(scopes) ||
    (context.kind === "authorize" && !scopes.includes("openid"))
  )
    return "invalid";
  return { ...identity, status, client_id, name, description, scopes };
}

function destination(body: unknown, kind: InteractionKind): string | undefined {
  if (!record(body)) return;
  const target = body.redirect_uri;
  if (target === "/" && kind === "logout") return target;
  if (typeof target !== "string" || !/^https?:\/\/[^/]/.test(target) || /[\\#\s]/.test(target))
    return;
  let url: URL;
  try {
    url = new URL(target);
  } catch {
    return;
  }
  if (url.username || url.password) return;
  if (
    url.protocol === "https:" ||
    /^http:\/\/(?:localhost|127\.0\.0\.1|\[::1\])(?::\d+)?(?:[/?]|$)/i.test(target)
  )
    return url.href;
}

function active(context: RequestContext) {
  if (context.userId) return currentRequest(context.kind) === context.request;
  const { pathname, search, hash } = window.location;
  return pathname === "/" && !search && hash === `#oidc=${context.request}`;
}

export async function guarded<T>(
  context: RequestContext,
  signal: AbortSignal,
  task: () => Promise<T>,
): Promise<T | "blocked" | "invalid" | "failed"> {
  const auth = getAuthClient();
  const outcome = await auth.coordinateSensitive<T | "invalid" | "failed">(async () => {
    const session = await auth.getSession(signal);
    if (!session.ok) return "failed";
    if ((session.value?.user_id ?? "") !== context.userId || !active(context)) return "invalid";
    return task();
  }, signal);
  if (outcome.ok) return outcome.value;
  return outcome.code === "write_coordination_unavailable" ? "blocked" : "failed";
}

export async function decide(
  context: RequestContext,
  allow: boolean,
  signal: AbortSignal,
): Promise<Decision> {
  return guarded<Decision>(context, signal, async () => {
    try {
      const result = await post("decision", context, signal, { kind: context.kind, allow });
      if (result?.response.status === 409) return "invalid";
      if (result?.response.status !== 200) return "failed";
      const target = destination(result.body, context.kind);
      if (!target || signal.aborted || !active(context)) return "failed";
      window.location.replace(target);
      return "leaving";
    } finally {
      // A missing reply does not imply that the Portal session survived.
      // 响应丢失并不表示门户会话仍然有效。
      if (context.kind === "logout" && allow) getAuthClient().notifySessionChange();
    }
  });
}

export async function cancelAuthorization(request: string): Promise<void> {
  const context: RequestContext = { request, kind: "authorize", userId: "" };
  if (!handle.test(request) || !active(context)) throw new Error("Invalid authorization request");
  const cancellation = new AbortController();
  const { signal } = cancellation;
  const stop = () => cancellation.abort();
  window.addEventListener("pagehide", stop, { signal });
  window.addEventListener("popstate", stop, { signal });
  window.addEventListener("hashchange", stop, { signal });
  try {
    const result = await decide(context, false, signal);
    if (result !== "leaving") throw new Error("Authorization cancellation failed");
  } finally {
    stop();
  }
}
