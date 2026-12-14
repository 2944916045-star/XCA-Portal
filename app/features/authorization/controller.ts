import { shallowRef } from "vue";
import type { AuthClient, AuthSnapshot } from "../auth/session/client";
import { type Permission, type PermissionResult, readPermissions, type Scope } from "./client";

type Session = Pick<AuthClient, "getSnapshot" | "revalidateSession" | "subscribe">;
type State = PermissionResult | { status: "loading" };
type Request = {
  id: string;
  abort: AbortController;
  task: Promise<void>;
  phase: "initial" | "verifying" | "reading";
};
// Expiry removes the display snapshot without polling the server.
// 权限快照到期后失效，不轮询服务端。
const freshnessMs = 5 * 60_000;

export class PermissionController {
  readonly state = shallowRef<State>({ status: "unauthenticated" });
  private subject: string | undefined;
  private current: Request | undefined;
  private until = 0;
  private expiry: ReturnType<typeof setTimeout> | undefined;
  private stop: (() => void) | undefined;
  private disposed = false;

  constructor(
    private readonly auth: Session,
    private readonly accountId: () => string,
    private readonly read = readPermissions,
    private readonly now = Date.now,
  ) {}

  start() {
    if (this.disposed || this.stop) return;
    this.stop = this.auth.subscribe((snapshot) => this.reconcile(snapshot));
    this.reconcile();
  }

  private verified(snapshot: AuthSnapshot) {
    const id = snapshot.identity?.user_id;
    return snapshot.status === "authenticated" &&
      !snapshot.needsReconciliation &&
      id === this.accountId()
      ? id
      : undefined;
  }

  reconcile(snapshot = this.auth.getSnapshot()) {
    if (!this.stop || this.disposed) return;
    const id = this.verified(snapshot);
    if (id && id === this.subject) return;
    this.subject = id;
    const request = this.current;
    if (
      request?.phase === "verifying" &&
      request.id === this.accountId() &&
      !snapshot.needsReconciliation &&
      (id || snapshot.status === "checking")
    )
      return;
    this.cancel();
    if (id) void this.load(id, false);
    else {
      this.state.value = {
        status: snapshot.status === "guest" ? "unauthenticated" : "unavailable",
      };
    }
  }

  private cancel() {
    this.current?.abort.abort();
    this.current = undefined;
    clearTimeout(this.expiry);
    this.until = 0;
  }

  dispose() {
    this.disposed = true;
    this.stop?.();
    this.cancel();
    this.state.value = { status: "unauthenticated" };
  }

  refresh(invalidated = false): Promise<void> {
    if (!this.stop || this.disposed) return Promise.resolve();
    const request = this.current;
    if (request && (request.phase === "verifying" || (!invalidated && request.phase === "reading")))
      return request.task;
    this.cancel();
    return this.load(this.accountId(), true);
  }

  private load(id: string, verify: boolean) {
    const deadline = this.now() + freshnessMs;
    const abort = new AbortController();
    const task = Promise.resolve().then(() => this.perform(id, abort, verify, deadline));
    this.current = { id, abort, task, phase: verify ? "verifying" : "initial" };
    this.state.value = { status: "loading" };
    return task;
  }

  private async perform(id: string, abort: AbortController, verify: boolean, deadline: number) {
    if (abort.signal.aborted) return;
    let result: PermissionResult = { status: "unavailable" };
    try {
      const session = verify ? await this.auth.revalidateSession() : undefined;
      if (abort.signal.aborted || this.current?.abort !== abort) return;
      if (verify) this.current.phase = "reading";
      if (
        (!session || (session.ok && session.value?.user_id === id)) &&
        this.verified(this.auth.getSnapshot()) === id
      ) {
        result = await this.read(abort.signal);
      }
    } catch {
      result = { status: "unavailable" };
    }
    if (abort.signal.aborted || this.current?.abort !== abort) return;
    this.current = undefined;
    if (result.status === "ready") {
      const remaining = deadline - this.now();
      if (
        remaining <= 0 ||
        result.value.user_id !== id ||
        this.verified(this.auth.getSnapshot()) !== id
      ) {
        result = { status: "unavailable" };
      } else {
        this.until = deadline;
        this.expiry = setTimeout(() => {
          this.state.value = { status: "unavailable" };
        }, remaining);
      }
    }
    this.state.value = result;
  }

  can(permission: Permission, scope: Scope) {
    const state = this.state.value;
    return (
      scope.type === "global" &&
      Object.keys(scope).length === 1 &&
      state.status === "ready" &&
      this.now() < this.until &&
      state.value.user_id === this.accountId() &&
      state.value.permissions.includes(permission)
    );
  }
}
