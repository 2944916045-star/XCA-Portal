import { getPasskeyWorkflow } from "../auth/passkey/workflow";
import { type AuthClient, getAuthClient } from "../auth/session/client";
import type { AcceptedCode, AuthIdentity, AuthResult } from "../auth/session/http";
import type { InvitationLink } from "../auth/session/invitation-link";
import { TERMINAL } from "./config";
import type { AuthGateway, CommandContext } from "./core/types";

type LoginContext = Pick<CommandContext, "ask" | "choose" | "write" | "t">;

export function createTerminalAuth(
  client: AuthClient = getAuthClient(),
  invitation?: () => InvitationLink | undefined,
): AuthGateway {
  return {
    getSession: (signal) => client.getSessionForDisplay?.(signal) ?? client.getSession(signal),
    logout(signal) {
      invitation?.()?.clear();
      return client.logout(signal);
    },
    async login(ctx, signal) {
      const link = invitation?.();
      if (!link?.pending) return login(client, ctx, signal);
      const discard = () => link.clear();
      signal.addEventListener("abort", discard, { once: true });
      try {
        return await login(client, ctx, signal, link);
      } finally {
        signal.removeEventListener("abort", discard);
        discard();
      }
    },
  };
}

async function passkeyEnabled(signal: AbortSignal): Promise<boolean> {
  return fetch("/api/v1/auth/passkeys/capabilities", {
    cache: "no-store",
    signal: AbortSignal.any([signal, AbortSignal.timeout(3_000)]),
  })
    .then(async (response) => {
      if (!response.ok) return false;
      const capabilities: unknown = await response.json();
      return (
        typeof capabilities === "object" &&
        capabilities !== null &&
        "authentication" in capabilities &&
        capabilities.authentication === true
      );
    })
    .catch(() => false);
}

async function login(
  client: AuthClient,
  ctx: LoginContext,
  signal: AbortSignal,
  link?: InvitationLink,
): Promise<AuthResult<AuthIdentity>> {
  const session = await client.getSession(signal);
  if (!session.ok) return session;
  if (session.value) {
    ctx.write(
      {
        type: "line",
        text: ctx.t("account.currentIdentity", { name: session.value.label }),
        tone: "muted",
      },
      { type: "links", items: [{ label: ctx.t("account.personal"), route: "/account" }] },
    );
    return { ok: true, value: session.value };
  }
  if (!(await client.canCoordinateWrites())) {
    return { ok: false, code: "write_coordination_unavailable" };
  }
  signal.throwIfAborted();
  const passkeys = typeof window === "undefined" ? undefined : getPasskeyWorkflow();
  const passkeyAvailable = passkeys?.supported() && (await passkeyEnabled(signal));
  signal.throwIfAborted();
  const linked = link?.pending;
  const method = await ctx.choose(ctx.t("auth.method"), [
    ...(passkeyAvailable ? [{ id: "passkey", label: ctx.t("passkeyQa.login") }] : []),
    { id: "existing", label: ctx.t("account.emailMethod") },
    { id: "invitation", label: ctx.t(linked ? "auth.invitationLink" : "auth.invitation") },
  ]);
  signal.throwIfAborted();
  if (method !== "invitation") link?.clear();
  if (method === "passkey" && passkeys) {
    const result = await passkeys.login(signal);
    if (result.ok) return result;
    if (result.code === "write_coordination_unavailable") return { ok: false, code: result.code };
    if (result.code === "already_authenticated") {
      const active = await client.getSession(signal);
      if (active.ok && active.value) return { ok: true, value: active.value };
    }
    ctx.write({ type: "line", text: ctx.t("account.passkeyCancelled"), tone: "muted" });
    return { ok: false, code: "invalid_request" };
  }
  const activate = method === "invitation";
  const requested = await requestCode(client, ctx, signal, activate, linked ? link : undefined);
  if (!requested.ok) return requested;
  signal.throwIfAborted();
  ctx.write({ type: "line", text: ctx.t("auth.codeSent"), tone: "muted" });
  const code = await ctx.ask({
    label: ctx.t("auth.code"),
    kind: "otp",
    timeoutMs: TERMINAL.limits.otpInputTimeout,
  });
  signal.throwIfAborted();
  const verified = await client.verifyCode({ flow_id: requested.value.flow_id, code }, signal);
  if (verified.ok && activate && passkeyAvailable) {
    ctx.write(
      { type: "line", text: ctx.t("account.activationGuide"), tone: "muted" },
      { type: "links", items: [{ label: ctx.t("account.personal"), route: "/account" }] },
    );
  }
  return verified;
}

async function requestCode(
  client: AuthClient,
  ctx: LoginContext,
  signal: AbortSignal,
  activate: boolean,
  link?: InvitationLink,
): Promise<AuthResult<AcceptedCode>> {
  const email = await ctx.ask({
    label: ctx.t(activate && link ? "auth.invitedEmail" : "auth.email"),
    kind: "text",
  });
  signal.throwIfAborted();
  if (!activate) return client.requestCode({ email }, signal);
  const invitation = link
    ? link.take()
    : await ctx.ask({ label: ctx.t("auth.invitationCode"), kind: "secret" });
  signal.throwIfAborted();
  if (invitation === undefined) return { ok: false, code: "invalid_request" };
  return client.requestCode({ email, invitation }, signal);
}
