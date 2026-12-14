import type { AuthFailure, AuthIdentity, AuthResult } from "./http";
import type { AuthSnapshot } from "./types";

export class DisplaySession {
  private fresh: { revision: number; until: number } | undefined;
  private retryUntil = 0;

  constructor(private readonly now = () => performance.now()) {}

  confirmed(revision: number): void {
    this.fresh = { revision, until: this.now() + 5_000 };
    this.retryUntil = 0;
  }

  rejected(result: AuthFailure): void {
    if (result.code === "rate_limited" && result.retryAfterSeconds) {
      this.retryUntil = this.now() + result.retryAfterSeconds * 1_000;
    }
  }

  read(
    revision: number,
    snapshot: AuthSnapshot,
    signal: AbortSignal | undefined,
    refresh: () => Promise<AuthResult<AuthIdentity | null>>,
  ): Promise<AuthResult<AuthIdentity | null>> {
    signal?.throwIfAborted();
    const now = this.now();
    if (
      this.fresh?.revision === revision &&
      this.fresh.until > now &&
      !snapshot.needsReconciliation &&
      (snapshot.status === "authenticated" || snapshot.status === "guest")
    ) {
      return Promise.resolve({ ok: true, value: snapshot.identity });
    }
    if (now < this.retryUntil) {
      return Promise.resolve({
        ok: false,
        code: "rate_limited",
        retryAfterSeconds: Math.ceil((this.retryUntil - now) / 1_000),
      });
    }
    return refresh();
  }
}
