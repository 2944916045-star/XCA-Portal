import { getPasskeyWorkflow } from "../auth/passkey/workflow";
import { type AuthClient, getAuthClient } from "../auth/session/client";
import { TERMINAL } from "./config";
import type { AuthGateway } from "./core/types";

export function createTerminalAuth(client: AuthClient = getAuthClient()): AuthGateway {
  return {
    getSession: (signal) => client.getSessionForDisplay?.(signal) ?? client.getSession(signal),
    logout: (signal) => client.logout(signal),
    async login(ctx, signal) {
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
      const passkeyAvailable =
        passkeys?.supported() &&
        (await fetch("/api/v1/auth/passkeys/capabilities", {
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
          .catch(() => false));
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
        if (result.code === "write_coordination_unavailable")
          return { ok: false, code: result.code };
        if (result.code === "already_authenticated") {
          const active = await client.getSession(signal);
          if (active.ok && active.value) return { ok: true, value: active.value };
        }
        ctx.write({ type: "line", text: ctx.t("account.passkeyCancelled"), tone: "muted" });
        return { ok: false, code: "invalid_request" };
      }
      const email = await ctx.ask({ label: ctx.t("auth.email"), kind: "text" });
      signal.throwIfAborted();
      const invitation =
        method === "invitation"
          ? await ctx.ask({ label: ctx.t("auth.invitationCode"), kind: "secret" })
          : undefined;
      signal.throwIfAborted();
      const requested = await client.requestCode(
        { email, ...(invitation === undefined ? {} : { invitation }) },
        signal,
      );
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
      if (verified.ok && invitation !== undefined && passkeyAvailable) {
        ctx.write(
          { type: "line", text: ctx.t("account.activationGuide"), tone: "muted" },
          { type: "links", items: [{ label: ctx.t("account.personal"), route: "/account" }] },
        );
      }
      return verified;
    },
  };
}
