import { getPasskeyWorkflow } from "../auth/passkey/workflow";
import { type AuthClient, getAuthClient } from "../auth/session/client";
import { type AcceptedCode, type AuthIdentity, type AuthResult, send } from "../auth/session/http";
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
        const result = await login(client, ctx, signal, link);
        if (!result.ok) {
          const key =
            result.code === "already_authenticated"
              ? "auth.invitationSignedIn"
              : "auth.invitationRestart";
          ctx.write({ type: "line", text: ctx.t(key), tone: "muted" });
        }
        return result;
      } finally {
        signal.removeEventListener("abort", discard);
        discard();
      }
    },
  };
}

async function passkeyEnabled(signal: AbortSignal): Promise<boolean> {
  const result = await send(fetch, "/api/v1/auth/passkeys/capabilities", undefined, signal, 3_000);
  if (!result?.response.ok) return false;
  const capabilities = result.body;
  return (
    typeof capabilities === "object" &&
    capabilities !== null &&
    "authentication" in capabilities &&
    capabilities.authentication === true
  );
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
    if (link) return { ok: false, code: "already_authenticated" };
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
  if (link) return activateInvitation(client, ctx, signal, link);
  const passkeys = typeof window === "undefined" ? undefined : getPasskeyWorkflow();
  const passkeyAvailable = passkeys?.supported() && (await passkeyEnabled(signal));
  signal.throwIfAborted();
  const method = await ctx.choose(ctx.t("auth.method"), [
    ...(passkeyAvailable ? [{ id: "passkey", label: ctx.t("passkeyQa.login") }] : []),
    { id: "existing", label: ctx.t("account.emailMethod") },
    { id: "invitation", label: ctx.t("auth.invitation") },
  ]);
  signal.throwIfAborted();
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
  const requested = await requestCode(client, ctx, signal, activate);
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
): Promise<AuthResult<AcceptedCode>> {
  const email = await ctx.ask({ label: ctx.t("auth.email"), kind: "text" });
  signal.throwIfAborted();
  if (!activate) return client.requestCode({ email }, signal);
  const invitation = await ctx.ask({ label: ctx.t("auth.invitationCode"), kind: "secret" });
  signal.throwIfAborted();
  return client.requestCode({ email, invitation }, signal);
}

async function requestInvitationCode(
  client: AuthClient,
  ctx: LoginContext,
  signal: AbortSignal,
  link: InvitationLink,
): Promise<AuthResult<AcceptedCode>> {
  const email = await ctx.ask({
    kind: "email",
    label: ctx.t("auth.invitationLink"),
    description: ctx.t("auth.invitedEmail"),
    submitLabel: ctx.t("auth.sendCode"),
  });
  signal.throwIfAborted();
  const invitation = link.take();
  if (!invitation) return { ok: false, code: "invalid_request" };
  return client.requestCode({ email: email.trim(), invitation }, signal);
}

async function activateInvitation(
  client: AuthClient,
  ctx: LoginContext,
  signal: AbortSignal,
  link: InvitationLink,
): Promise<AuthResult<AuthIdentity>> {
  if (!link.pending) return { ok: false, code: "invalid_request" };
  const requested = await requestInvitationCode(client, ctx, signal, link);
  if (!requested.ok) return requested;
  let error: string | undefined;
  for (;;) {
    signal.throwIfAborted();
    const code = await ctx.ask({
      kind: "otp",
      label: ctx.t("auth.activationCode"),
      description: ctx.t("auth.activationMail"),
      submitLabel: ctx.t("auth.activate"),
      timeoutMs: TERMINAL.limits.otpInputTimeout,
      error,
    });
    signal.throwIfAborted();
    const result = await client.verifyCode({ flow_id: requested.value.flow_id, code }, signal);
    if (result.ok) {
      ctx.write(
        { type: "line", text: ctx.t("auth.activated"), tone: "success" },
        { type: "links", items: [{ label: ctx.t("account.personal"), route: "/account" }] },
      );
      return result;
    }
    if (
      result.code !== "invalid_or_expired_code" ||
      Date.parse(requested.value.expires_at) <= Date.now()
    )
      return result;
    error = ctx.t("auth.invalidCode");
  }
}
