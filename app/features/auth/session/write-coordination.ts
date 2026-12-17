import { deferred } from "../../../utils/deferred";
import type { AuthClientOptions } from "./types";

// Only a cancellation correlation ID is shared across tabs, never session credentials.
// 跨标签仅共享取消操作 ID，不存放任何认证凭证。
export function pendingOperation(storage: AuthClientOptions["storage"]) {
  let store = storage;
  try {
    store ??= typeof window === "undefined" ? undefined : window.localStorage;
    const id = store?.getItem("xca-auth-operation-v1");
    if (id && /^[0-9a-f-]{36}$/.test(id)) return { store, id };
  } catch {
    // Storage is optional; the in-memory barrier still protects the active tab.
    // 存储不可用时仍由内存中的记录保护当前标签页。
  }
  return { store, id: undefined };
}

const WRITE_LOCK = "xca-auth-identity-write-v1";
const PROBE_LOCK = "xca-auth-coordination-probe-v1";

function lockManager(): LockManager | undefined {
  try {
    if (window.isSecureContext === false) return undefined;
    const locks = window.navigator?.locks;
    return typeof locks?.request === "function" ? locks : undefined;
  } catch {
    return undefined;
  }
}

export class WriteCoordinator {
  private available: Promise<boolean> | undefined;
  private running = false;

  canWrite(): Promise<boolean> {
    if (typeof window === "undefined") return Promise.resolve(true);
    this.available ??= this.probe();
    return this.available;
  }

  private async probe(): Promise<boolean> {
    const locks = lockManager();
    if (!locks) return false;
    const { promise: timedOut, resolve } = deferred<boolean>();
    const timer = setTimeout(() => resolve(false), 3_000);
    try {
      // Probe the API without waiting on an actual portal authentication write.
      // 探测接口是否可用，不等待门户正在执行的认证写入。
      return await Promise.race([
        locks.request(PROBE_LOCK, { ifAvailable: true }, () => true),
        timedOut,
      ]);
    } catch {
      return false;
    } finally {
      clearTimeout(timer);
    }
  }

  async run<T>(task: () => Promise<T>, blocked: T, busy: T, signal?: AbortSignal): Promise<T> {
    signal?.throwIfAborted();
    if (typeof window !== "undefined") {
      const supported = await this.canWrite();
      signal?.throwIfAborted();
      const locks = supported ? lockManager() : undefined;
      if (!locks) return blocked;
      let entered = false;
      const protectedWrite = (lock: Lock | null) => {
        signal?.throwIfAborted();
        if (!lock) return blocked;
        entered = true;
        return task();
      };
      try {
        return await (signal
          ? locks.request(WRITE_LOCK, { signal }, protectedWrite)
          : locks.request(WRITE_LOCK, protectedWrite));
      } catch (error) {
        signal?.throwIfAborted();
        if (entered) throw error;
        this.available = Promise.resolve(false);
        return blocked;
      }
    }
    // The local branch is used by non-browser consumers and never runs in a browser tab.
    // 此分支只用于非浏览器调用方，不会在浏览器标签页中运行。
    if (this.running) return busy;
    this.running = true;
    try {
      return await task();
    } finally {
      this.running = false;
    }
  }
}
