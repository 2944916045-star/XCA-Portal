import type { components } from "../../../../backend/api/openapi.generated";
import { DisplaySession } from "./display-session";
import {
  type AcceptedCode,
  type AuthIdentity,
  type AuthResult,
  type Fetcher,
  failure,
  type HttpResponse,
  type PasskeyAuthResult,
  passkeyFailure,
  send,
  sendCode,
  sessionFrom,
} from "./http";
import { startTabSync, type TabSync } from "./tab-sync";
import type { AuthClient, AuthClientOptions, AuthSnapshot } from "./types";
import { pendingOperation, WriteCoordinator } from "./write-coordination";

export type { AuthIdentity, AuthResult, PasskeyAuthResult } from "./http";
export type { AuthClient, AuthClientOptions, AuthSnapshot } from "./types";

type SessionRead = Promise<AuthResult<AuthIdentity | null>>;

class BrowserAuthClient implements AuthClient {
  private snapshot: AuthSnapshot = {
    status: "unknown",
    identity: null,
    needsReconciliation: false,
  };
  private readonly listeners = new Set<(snapshot: AuthSnapshot) => void>();
  private version = 0;
  private readonly displaySession = new DisplaySession();
  private profileRevision = 0;
  private pendingWrite = false;
  private pendingCode = false;
  private readonly writes = new WriteCoordinator();
  private codeDeadline: { email: string; until: number } | undefined;
  // An interrupted write may commit after any single session query.
  // 中断的写入可能在任意一次会话查询后提交。
  private uncertainWrite = false;
  private uncertainOperationId: string | undefined;
  private readonly storage: AuthClientOptions["storage"];
  private users = 0;
  private lifecycle: AbortController | undefined;
  private suspended = false;
  private sharedRead: { version: number; task: SessionRead } | undefined;
  private tabSync: TabSync | undefined;
  private readonly fetcher: Fetcher;
  private readonly timeoutMs: number;
  private readonly browserWindow: AuthClientOptions["window"];
  private readonly browserDocument: AuthClientOptions["document"];
  private readonly createChannel: AuthClientOptions["createChannel"];

  constructor(options: AuthClientOptions) {
    this.fetcher = options.fetch ?? ((input, init) => fetch(input, init));
    this.timeoutMs = options.timeoutMs ?? 15_000;
    this.browserWindow = options.window ?? (typeof window === "undefined" ? undefined : window);
    this.browserDocument =
      options.document ?? (typeof document === "undefined" ? undefined : document);
    const pending = pendingOperation(options.storage);
    this.storage = pending.store;
    this.uncertainOperationId = pending.id;
    this.uncertainWrite = this.snapshot.needsReconciliation = pending.id !== undefined;
    this.createChannel =
      options.createChannel ??
      (this.browserWindow && typeof BroadcastChannel !== "undefined"
        ? () => new BroadcastChannel("xca-auth")
        : undefined);
  }

  getSnapshot(): AuthSnapshot {
    return {
      ...this.snapshot,
      needsReconciliation: this.pendingWrite || this.snapshot.needsReconciliation,
      identity: this.snapshot.identity && { ...this.snapshot.identity },
    };
  }

  subscribe(listener: (snapshot: AuthSnapshot) => void): () => void {
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
    };
  }

  private update(patch?: Partial<AuthSnapshot>): void {
    if (patch) this.snapshot = { ...this.snapshot, ...patch };
    for (const listener of this.listeners) listener(this.getSnapshot());
  }

  private refresh = (shared = false): void => {
    if (this.suspended) return;
    const task = shared ? this.revalidateSession() : this.getSession(this.lifecycle?.signal);
    void task.catch((error: unknown) => {
      if (!(error instanceof DOMException && error.name === "AbortError")) throw error;
    });
  };
  revalidateSession(): SessionRead {
    if (this.sharedRead?.version === this.version) return this.sharedRead.task;
    const task = this.getSession(this.lifecycle?.signal).finally(() => {
      if (this.sharedRead?.task === task) this.sharedRead = undefined;
    });
    this.sharedRead = { version: this.version, task };
    return task;
  }
  private checkForeground = (): void => this.refresh(true);

  private visible = (): void => {
    if (this.browserDocument?.visibilityState === "visible") this.checkForeground();
  };
  private reconcileTab = (uncertain: boolean, profileChanged?: boolean): void => {
    if (profileChanged) this.profileRevision += 1;
    else {
      this.uncertainWrite ||= uncertain;
      this.update({ needsReconciliation: true });
    }
    this.refresh();
  };

  start(): () => void {
    this.users += 1;
    if (this.users === 1) {
      this.suspended = false;
      this.lifecycle = new AbortController();
      this.browserWindow?.addEventListener("focus", this.checkForeground);
      this.browserDocument?.addEventListener("visibilitychange", this.visible);
      this.tabSync = startTabSync(
        this.createChannel,
        this.browserWindow,
        this.storage,
        this.reconcileTab,
      );
      this.refresh();
    }
    let stopped = false;
    return () => {
      if (stopped) return;
      stopped = true;
      this.users -= 1;
      if (this.users === 0) {
        this.suspended = true;
        this.version += 1;
        this.lifecycle?.abort();
        this.lifecycle = undefined;
        this.browserWindow?.removeEventListener("focus", this.checkForeground);
        this.browserDocument?.removeEventListener("visibilitychange", this.visible);
        this.tabSync?.stop();
        this.tabSync = undefined;
      }
    };
  }

  async getSessionForDisplay(signal?: AbortSignal): Promise<AuthResult<AuthIdentity | null>> {
    return this.displaySession.read(this.version, this.getSnapshot(), signal, () =>
      this.getSession(signal),
    );
  }

  async getSession(signal?: AbortSignal): Promise<AuthResult<AuthIdentity | null>> {
    if (signal?.aborted) throw new DOMException("Aborted", "AbortError");
    const version = ++this.version;
    const previousStatus = this.snapshot.status;
    if (
      previousStatus === "unknown" ||
      previousStatus === "error" ||
      this.snapshot.needsReconciliation
    )
      this.update({ status: "checking" });
    let response: HttpResponse;
    try {
      response = await send(
        this.fetcher,
        "/api/v1/auth/session",
        undefined,
        signal,
        this.timeoutMs,
      );
    } catch (error) {
      if (version === this.version)
        this.update({ status: previousStatus === "checking" ? "unknown" : previousStatus });
      throw error;
    }
    if (version !== this.version || this.pendingWrite)
      return { ok: false, code: "service_unavailable" };
    const identity = sessionFrom(response);
    if (identity !== undefined) {
      this.displaySession.confirmed(version);
      this.update({
        status: identity ? "authenticated" : "guest",
        identity,
        needsReconciliation: this.uncertainWrite,
        ...(this.profileRevision ? { profileRevision: this.profileRevision } : {}),
      });
      return { ok: true, value: identity };
    }
    this.update({ status: "error" });
    const result = failure(response, "session");
    this.displaySession.rejected(result);
    return result;
  }

  notifyPasskeyInventory(): void {
    this.tabSync?.notifyPasskeyInventory();
  }

  async refreshIdentityAfterProfileUpdate(signal?: AbortSignal): Promise<void> {
    // Signal invalidation only: other tabs fetch the authoritative session themselves.
    // 只广播失效信号，其他标签页自行从服务端读取会话。
    this.tabSync?.notify(false, true);
    await this.getSession(signal);
  }

  async requestCode(
    input: components["schemas"]["EmailCodeRequest"],
    signal?: AbortSignal,
  ): Promise<AuthResult<AcceptedCode>> {
    if (this.pendingCode) return { ok: false, code: "service_unavailable" };
    this.pendingCode = true;
    try {
      return await this.serializeWrite(async () => {
        const result = await this.guardLogin(signal);
        if (!result.ok) return result;
        const seconds = this.codeRetryAfter(input.email);
        if (seconds > 0) return { ok: false, code: "rate_limited", retryAfterSeconds: seconds };
        if (this.codeDeadline?.email !== input.email.trim().toLowerCase())
          this.codeDeadline = undefined;
        const reply = await sendCode(this.fetcher, input, signal, this.timeoutMs);
        if (!reply.ok && reply.code === "already_authenticated") this.refresh();
        this.rememberCodeCooldown(
          input.email,
          reply.ok ? reply.value.retryAfterSeconds : reply.retryAfterSeconds,
        );
        return reply;
      }, signal);
    } finally {
      this.pendingCode = false;
    }
  }

  codeRetryAfter(email: string): number {
    if (this.codeDeadline?.email !== email.trim().toLowerCase()) return 0;
    return Math.max(0, Math.ceil((this.codeDeadline.until - Date.now()) / 1000));
  }

  private rememberCodeCooldown(email: string, seconds: number | undefined): void {
    if (seconds === undefined) return;
    this.codeDeadline = { email: email.trim().toLowerCase(), until: Date.now() + seconds * 1000 };
  }

  private async guardLogin(signal?: AbortSignal): Promise<AuthResult<null>> {
    const settled = await this.settlePreviousWrite(signal);
    if (!settled.ok) return settled;
    if (typeof window === "undefined") return { ok: true, value: null };
    // Recheck the cookie under the shared write lock, even if another tab has not notified us.
    // 在共享写锁内重新核对 Cookie，不依赖其他标签页及时发送通知。
    const session = await this.getSession(signal);
    if (!session.ok) return session;
    return session.value ? { ok: false, code: "already_authenticated" } : { ok: true, value: null };
  }

  private async settlePreviousWrite(signal?: AbortSignal): Promise<AuthResult<null>> {
    if (this.pendingWrite) return { ok: false, code: "service_unavailable" };
    let stored: string | null = null;
    try {
      stored = this.storage?.getItem("xca-auth-operation-v1") ?? null;
    } catch {
      return { ok: false, code: "service_unavailable" };
    }
    const operation = this.uncertainOperationId ?? stored;
    if (operation) {
      const barrier = await send(
        this.fetcher,
        "/api/v1/auth/operations/abandon",
        { operation_id: operation },
        signal,
        this.timeoutMs,
      );
      if (barrier?.response.status !== 204) {
        return { ok: false, code: "service_unavailable" };
      }
      this.uncertainOperationId = undefined;
      this.uncertainWrite = false;
      this.persistOperation();
    }
    if (this.snapshot.needsReconciliation) {
      const result = await this.getSession(signal);
      if (!result.ok) return result;
    }
    return { ok: true, value: null };
  }

  private persistOperation(id?: string): boolean {
    try {
      if (id) this.storage?.setItem("xca-auth-operation-v1", id);
      else this.storage?.removeItem("xca-auth-operation-v1");
      return this.storage !== undefined || typeof window === "undefined";
    } catch {
      return false;
    }
  }

  private beginWrite(signal?: AbortSignal): string | undefined {
    if (signal?.aborted) throw new DOMException("Aborted", "AbortError");
    if (this.pendingWrite) return undefined;
    const operation = crypto.randomUUID();
    if (!this.persistOperation(operation)) return undefined;
    this.pendingWrite = true;
    this.version += 1;
    this.update();
    return operation;
  }

  private finishWrite(uncertain: boolean, operation: string, value?: AuthIdentity | null): void {
    this.pendingWrite = false;
    this.version += 1;
    if (uncertain) {
      this.uncertainWrite = true;
      this.uncertainOperationId = operation;
      this.update({ needsReconciliation: true });
      this.tabSync?.notify(true);
    } else {
      this.uncertainOperationId = undefined;
      this.persistOperation();
    }
    if (!uncertain && value !== undefined) {
      this.update({ status: value ? "authenticated" : "guest", identity: value });
      this.tabSync?.notify(this.uncertainWrite);
    } else if (this.snapshot.status === "checking") {
      this.update({ status: this.snapshot.identity ? "authenticated" : "unknown" });
    } else if (!uncertain) this.update();
    if (this.snapshot.needsReconciliation) this.refresh();
  }

  private async serializeWrite<T>(
    task: () => Promise<AuthResult<T>>,
    signal?: AbortSignal,
  ): Promise<AuthResult<T>> {
    return this.serializeLocked(task, { ok: false, code: "service_unavailable" }, signal);
  }

  canCoordinateWrites(): Promise<boolean> {
    return this.writes.canWrite();
  }

  private serializeLocked<T>(
    task: () => Promise<T>,
    unavailable: T,
    signal?: AbortSignal,
  ): Promise<T | { ok: false; code: "write_coordination_unavailable" }> {
    return this.writes.run<T | { ok: false; code: "write_coordination_unavailable" }>(
      task,
      { ok: false, code: "write_coordination_unavailable" },
      unavailable,
      signal,
    );
  }

  async verifyCode(
    input: components["schemas"]["EmailVerifyRequest"],
    signal?: AbortSignal,
  ): Promise<AuthResult<AuthIdentity>> {
    return this.serializeWrite(async () => {
      const result = await this.guardLogin(signal);
      if (!result.ok) return result;
      const operation = this.beginWrite(signal);
      if (!operation) return { ok: false, code: "service_unavailable" };
      try {
        const response = await send(
          this.fetcher,
          "/api/v1/auth/email/verify",
          input,
          signal,
          this.timeoutMs,
          { "X-XCA-Auth-Operation": operation },
        );
        const identity = sessionFrom(response);
        if (identity) {
          this.finishWrite(false, operation, identity);
          return { ok: true, value: identity };
        }
        const result = failure(response, "verify");
        this.finishWrite(result.code === "service_unavailable", operation);
        if (result.code === "already_authenticated") this.refresh();
        return result;
      } catch (error) {
        this.finishWrite(true, operation);
        throw error;
      }
    }, signal);
  }

  async verifyPasskey(
    input: components["schemas"]["PasskeyAuthenticationRequest"],
    signal?: AbortSignal,
  ): Promise<PasskeyAuthResult<AuthIdentity>> {
    return this.serializeLocked(
      async () => {
        const result = await this.guardLogin(signal);
        if (!result.ok) return result;
        const operation = this.beginWrite(signal);
        if (!operation) return { ok: false, code: "service_unavailable" };
        try {
          const response = await send(
            this.fetcher,
            "/api/v1/auth/passkeys/authentication/verify",
            input,
            signal,
            this.timeoutMs,
            { "X-XCA-Auth-Operation": operation },
          );
          const identity = sessionFrom(response);
          if (identity) {
            this.finishWrite(false, operation, identity);
            return { ok: true, value: identity };
          }
          const failure = passkeyFailure(response);
          this.finishWrite(response === null || failure.code === "service_unavailable", operation);
          if (failure.code === "already_authenticated") this.refresh();
          return failure;
        } catch (error) {
          this.finishWrite(true, operation);
          throw error;
        }
      },
      { ok: false, code: "service_unavailable" },
      signal,
    );
  }

  async coordinateSensitive<T>(
    task: () => Promise<T>,
    signal?: AbortSignal,
  ): Promise<AuthResult<T>> {
    return this.serializeLocked(
      async () => {
        const result = await this.settlePreviousWrite(signal);
        if (!result.ok) return result;
        return { ok: true, value: await task() };
      },
      { ok: false, code: "service_unavailable" },
      signal,
    );
  }

  notifySessionChange(): void {
    this.tabSync?.notify(false);
    this.reconcileTab(false);
  }

  async logout(signal?: AbortSignal, expectedUser?: string): Promise<AuthResult<null>> {
    return this.serializeWrite(async () => {
      const result = await this.settlePreviousWrite(signal);
      if (!result.ok) return result;
      if (expectedUser !== undefined) {
        const session = await this.getSession(signal);
        if (!session.ok) return session;
        if (session.value?.user_id !== expectedUser) return { ok: false, code: "invalid_request" };
      }
      const operation = this.beginWrite(signal);
      if (!operation) return { ok: false, code: "service_unavailable" };
      try {
        const response = await send(
          this.fetcher,
          "/api/v1/auth/logout",
          {},
          signal,
          this.timeoutMs,
          {
            "X-XCA-Auth-Operation": operation,
            ...(expectedUser ? { "X-XCA-Expected-User": expectedUser } : {}),
          },
        );
        if (response?.response.status === 204) {
          this.finishWrite(false, operation, null);
          return { ok: true, value: null };
        }
        const result = failure(response, "logout");
        this.finishWrite(result.code === "service_unavailable", operation);
        return result;
      } catch (error) {
        this.finishWrite(true, operation);
        throw error;
      }
    }, signal);
  }
}

export function createAuthClient(options: AuthClientOptions = {}): AuthClient {
  return new BrowserAuthClient(options);
}

let browserClient: AuthClient | undefined;
export function getAuthClient(): AuthClient {
  if (typeof window === "undefined") return createAuthClient();
  browserClient ??= createAuthClient();
  return browserClient;
}
