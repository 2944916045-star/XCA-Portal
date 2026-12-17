import type { components } from "../../../backend/api/openapi.generated";
import { normalizedLogin } from "../../utils/login";
import { isUUID } from "../../utils/uuid";
import { acceptedFrom, requestWithTimeout, retryAfter } from "../auth/session/http";
import { avatarStyle, type ProfileInput, validProgram } from "./profile";

export type AccountProfile = components["schemas"]["AccountProfile"];
export type AccountOverview = components["schemas"]["AccountCenter"];
export type ProfileCodeRequest = components["schemas"]["AccountProfileCodeRequest"];
export type CodeTarget = ProfileCodeRequest["target"];
export type CodeReply = AccountReply<components["schemas"]["EmailCodeAccepted"]>;
export type AccountFailure =
  | "unauthenticated"
  | "invalid"
  | "invalidCode"
  | "rateLimited"
  | "conflict"
  | "loginUnavailable"
  | "unavailable";
export type AccountReply<T> = ({ ok: true; value: T } | { ok: false; code: AccountFailure }) & {
  retryAfterSeconds?: number;
};

function record(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function timestamp(value: unknown): value is string {
  return typeof value === "string" && Number.isFinite(Date.parse(value));
}

function profileFrom(value: unknown): AccountProfile | undefined {
  if (
    !record(value) ||
    typeof value.real_name !== "string" ||
    typeof value.login_name !== "string" ||
    normalizedLogin(value.login_name) !== value.login_name ||
    typeof value.bio !== "string" ||
    typeof value.college !== "string" ||
    typeof value.major !== "string" ||
    !validProgram(value.college, value.major) ||
    typeof value.class_name !== "string" ||
    typeof value.email !== "string" ||
    !value.email ||
    !avatarStyle(value.avatar_style) ||
    !timestamp(value.updated_at) ||
    typeof value.version !== "number" ||
    !Number.isSafeInteger(value.version) ||
    value.version < 1
  )
    return undefined;
  return {
    login_name: value.login_name,
    real_name: value.real_name,
    bio: value.bio,
    avatar_style: value.avatar_style,
    college: value.college,
    major: value.major,
    class_name: value.class_name,
    email: value.email,
    updated_at: value.updated_at,
    version: value.version,
  };
}

function membershipFrom(value: unknown): AccountOverview["membership"] | undefined {
  if (value === null) return null;
  if (
    !record(value) ||
    (value.status !== "pending" &&
      value.status !== "active" &&
      value.status !== "suspended" &&
      value.status !== "left") ||
    (value.joined_at !== null && !timestamp(value.joined_at)) ||
    !Array.isArray(value.departments)
  )
    return undefined;
  const departments: NonNullable<AccountOverview["membership"]>["departments"] = [];
  for (const department of value.departments) {
    if (
      !record(department) ||
      typeof department.slug !== "string" ||
      typeof department.name_zh !== "string" ||
      typeof department.name_en !== "string"
    )
      return undefined;
    departments.push({
      slug: department.slug,
      name_zh: department.name_zh,
      name_en: department.name_en,
    });
  }
  return { status: value.status, joined_at: value.joined_at, departments };
}

function accountFrom(value: unknown): AccountOverview | undefined {
  if (!record(value) || !record(value.account)) return undefined;
  const { id, status, authentication_method, created_at } = value.account;
  const profile = profileFrom(value.profile);
  const membership = membershipFrom(value.membership);
  if (
    !isUUID(id) ||
    (status !== "active" && status !== "disabled") ||
    (authentication_method !== "email_otp" &&
      authentication_method !== "passkey" &&
      authentication_method !== "unknown") ||
    !timestamp(created_at) ||
    !profile ||
    membership === undefined
  )
    return undefined;
  return {
    account: { id, status, authentication_method, created_at },
    profile,
    membership,
  };
}

async function rejectedWrite(response: Response): Promise<AccountReply<never>> {
  const body: unknown = await response.json();
  const code = record(body) && record(body.error) && body.error.code;
  if (response.status === 400)
    return { ok: false, code: code === "invalid_or_expired_code" ? "invalidCode" : "invalid" };
  if (code === "profile_version_conflict") return { ok: false, code: "conflict" };
  if (code === "login_name_unavailable") return { ok: false, code: "loginUnavailable" };
  return { ok: false, code: "unavailable" };
}

function request<T>(
  path: "/api/v1/account/me" | "/api/v1/account/profile" | "/api/v1/account/profile/code",
  decode: (value: unknown) => T | undefined,
  signal: AbortSignal,
  input?: ProfileInput | ProfileCodeRequest,
): Promise<AccountReply<T>> {
  const sendingCode = path === "/api/v1/account/profile/code";
  return requestWithTimeout<AccountReply<T>>(signal, 15_000, async (requestSignal) => {
    const response = await fetch(path, {
      credentials: "same-origin",
      cache: "no-store",
      signal: requestSignal,
      ...(input
        ? {
            method: sendingCode ? "POST" : "PUT",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify(input),
          }
        : {}),
    });
    if (response.status === 401) return { ok: false, code: "unauthenticated" };
    if (response.status === 429)
      return { ok: false, code: "rateLimited", retryAfterSeconds: retryAfter(response.headers) };
    if (input && (response.status === 400 || response.status === 409))
      return rejectedWrite(response);
    if (response.status !== (sendingCode ? 202 : 200)) return { ok: false, code: "unavailable" };
    const value = decode(await response.json());
    if (value === undefined) return { ok: false, code: "unavailable" };
    return sendingCode
      ? { ok: true, value, retryAfterSeconds: retryAfter(response.headers) }
      : { ok: true, value };
  }).catch(() => ({ ok: false, code: "unavailable" }) as const);
}

export function requestProfileCode(
  input: ProfileCodeRequest,
  signal: AbortSignal,
): Promise<CodeReply> {
  return request("/api/v1/account/profile/code", acceptedFrom, signal, input);
}

export function getAccount(signal: AbortSignal): Promise<AccountReply<AccountOverview>> {
  return request("/api/v1/account/me", accountFrom, signal);
}

export function updateProfile(
  input: ProfileInput,
  signal: AbortSignal,
): Promise<AccountReply<AccountProfile>> {
  return request("/api/v1/account/profile", profileFrom, signal, input);
}
