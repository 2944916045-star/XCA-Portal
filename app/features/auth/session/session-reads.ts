import { deferred } from "../../../utils/deferred";
import type { AuthIdentity, AuthResult } from "./http";

type Result = AuthResult<AuthIdentity | null>;
type Pending = { version: number; foreground?: PromiseWithResolvers<Result> };
export type SessionRead = Promise<Result>;

// A foreground check can follow a newer read, but a write must check the cookie under its lock.
// 回到前台时可跟随更新的读取，写操作则必须在取得锁后重新核对 Cookie。
export class SessionReads {
  private revision = 0;
  private pending?: Pending;

  constructor(private readonly read: (version: number, signal?: AbortSignal) => SessionRead) {}

  get version() {
    return this.revision;
  }

  invalidate() {
    this.revision++;
    this.pending?.foreground?.resolve({ ok: false, code: "service_unavailable" });
    this.pending = undefined;
  }

  // Stop sharing before session listeners can ask for another check.
  // 通知会话订阅者前结束共享，以便后续复核发起新请求。
  received(version: number) {
    if (this.pending?.version === version) this.pending = undefined;
  }

  start(signal?: AbortSignal, foreground = false): SessionRead {
    if (foreground && this.pending) {
      this.pending.foreground ??= deferred<Result>();
      return this.pending.foreground.promise;
    }
    const version = ++this.revision;
    const waiting = foreground ? deferred<Result>() : undefined;
    const pending = this.pending ?? { version, foreground: waiting };
    pending.version = version;
    this.pending = pending;
    const task = this.read(version, signal);
    const settle = () => {
      if (pending.version === version) pending.foreground?.resolve(task);
    };
    void task.then(settle, settle);
    return waiting?.promise ?? task;
  }
}
