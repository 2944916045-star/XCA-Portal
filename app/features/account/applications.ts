import type { Fetcher } from "../auth/session/http";
import { record } from "../authorization/assignment-records";
import { forSubject } from "../authorization/subject-fetch";
import { type Scope, validScopes } from "../oidc/interaction";

export type AuthorizedApp = {
  client_id: string;
  name: string;
  description: string;
  scopes: Scope[];
  granted_at: string;
  sessions: number;
};

export type ApplicationsResult =
  | { status: "ready"; items: AuthorizedApp[] }
  | { status: "disabled" | "unavailable" | "unauthenticated" };

function applicationsFrom(body: unknown, userId: string): ApplicationsResult {
  if (!record(body) || body.user_id !== userId || !Array.isArray(body.applications))
    return { status: "unavailable" };
  const items: AuthorizedApp[] = [];
  const seen = new Set<string>();
  for (const item of body.applications) {
    if (!record(item)) return { status: "unavailable" };
    const { client_id, name, description, scopes, granted_at, sessions } = item;
    if (
      typeof client_id !== "string" ||
      !/^[A-Za-z0-9][A-Za-z0-9._-]{0,41}$/.test(client_id) ||
      seen.has(client_id) ||
      typeof name !== "string" ||
      !name.trim() ||
      typeof description !== "string" ||
      !validScopes(scopes) ||
      !scopes.includes("openid") ||
      typeof granted_at !== "string" ||
      !/^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d+)?(?:Z|[+-]\d\d:\d\d)$/.test(granted_at) ||
      !Number.isFinite(Date.parse(granted_at)) ||
      typeof sessions !== "number" ||
      !Number.isSafeInteger(sessions) ||
      sessions < 0
    )
      return { status: "unavailable" };
    seen.add(client_id);
    items.push({ client_id, name, description, scopes, granted_at, sessions });
  }
  return { status: "ready", items };
}

function requestApplications(
  fetcher: Fetcher,
  userId: string,
  signal: AbortSignal,
  revoke?: string,
) {
  return forSubject(fetcher, userId)("/api/v1/oidc/applications", {
    mode: "same-origin",
    referrerPolicy: "no-referrer",
    signal: AbortSignal.any([signal, AbortSignal.timeout(15_000)]),
    ...(revoke === undefined
      ? { method: "GET" }
      : {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ client_id: revoke }),
        }),
  });
}

export async function readApplications(
  fetcher: Fetcher,
  userId: string,
  signal: AbortSignal,
): Promise<ApplicationsResult> {
  const response = await requestApplications(fetcher, userId, signal);
  if (response.status === 404) return { status: "disabled" };
  if (response.status === 401) return { status: "unauthenticated" };
  if (response.status !== 200) return { status: "unavailable" };
  return applicationsFrom(await response.json(), userId);
}

export type RevocationResult = "revoked" | "failed" | "uncertain";

export async function revokeApplication(
  fetcher: Fetcher,
  userId: string,
  clientId: string,
  signal: AbortSignal,
): Promise<RevocationResult> {
  try {
    const response = await requestApplications(fetcher, userId, signal, clientId);
    if (response.status === 204) return "revoked";
    return response.status >= 400 && response.status < 500 ? "failed" : "uncertain";
  } catch {
    return "uncertain";
  }
}
