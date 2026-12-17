import { onBeforeUnmount, onMounted, type Ref, ref, shallowRef, watch } from "vue";
import { type AuthClient, type AuthSnapshot, getAuthClient } from "../auth/session/client";
import type { Fetcher } from "../auth/session/http";
import {
  type ApplicationsResult,
  type AuthorizedApp,
  type RevocationResult,
  readApplications,
  revokeApplication,
} from "./applications";

type State = ApplicationsResult | { status: "loading" };

export class ApplicationsController {
  readonly state = shallowRef<State>({ status: "loading" });
  readonly target = shallowRef<AuthorizedApp>();
  readonly revoking = ref(false);
  readonly notice = ref<RevocationResult>();
  private userId: string | undefined;
  private unsubscribe: (() => void) | undefined;
  private request: AbortController | undefined;

  constructor(
    private readonly auth: AuthClient,
    readonly writesReady: Ref<boolean | undefined>,
    private readonly fetcher: Fetcher = fetch,
  ) {}

  start(userId: string, verify = false) {
    this.stop();
    this.userId = userId;
    this.unsubscribe = this.auth.subscribe((session) => {
      if (!this.verified(session)) this.clear();
    });
    return this.load(verify);
  }

  stop = () => {
    this.unsubscribe?.();
    this.unsubscribe = undefined;
    this.userId = undefined;
    this.clear();
  };

  private verified(session: AuthSnapshot = this.auth.getSnapshot()) {
    return (
      session.status === "authenticated" &&
      !session.needsReconciliation &&
      session.identity?.user_id === this.userId
    );
  }

  private clear() {
    this.request?.abort();
    this.request = undefined;
    this.state.value = { status: "unavailable" };
    this.notice.value = undefined;
    this.target.value = undefined;
    this.revoking.value = false;
  }

  private async load(verify: boolean, notice?: RevocationResult, background = false) {
    const userId = this.userId;
    if (!userId || this.revoking.value) return;
    if (!background) {
      this.clear();
      this.state.value = { status: "loading" };
    }
    const request = new AbortController();
    this.request = request;
    this.notice.value = notice;
    const { signal } = request;
    try {
      const session = verify ? await this.auth.revalidateSession() : undefined;
      if (signal.aborted) return;
      if (!this.verified() || (session && (!session.ok || session.value?.user_id !== userId))) {
        this.clear();
        return;
      }
      const result = await readApplications(this.fetcher, userId, signal);
      if (signal.aborted) return;
      if (result.status === "unauthenticated") {
        this.clear();
        await this.auth.revalidateSession();
        return;
      }
      const target = this.target.value;
      if (target) {
        this.target.value =
          result.status === "ready"
            ? result.items.find(
                (item) =>
                  item.client_id === target.client_id &&
                  item.granted_at === target.granted_at &&
                  item.name === target.name &&
                  item.scopes.length === target.scopes.length &&
                  item.scopes.every((scope, index) => scope === target.scopes[index]),
              )
            : undefined;
      }
      this.state.value = result;
    } catch {
      if (!signal.aborted) {
        this.target.value = undefined;
        this.state.value = { status: "unavailable" };
      }
    } finally {
      if (this.request === request) this.request = undefined;
    }
  }

  refresh = () => this.load(true);

  foreground() {
    if (!this.request) return this.load(true, this.notice.value, true);
  }

  select = (app: AuthorizedApp) => {
    const state = this.state.value;
    if (
      state.status === "ready" &&
      state.items.includes(app) &&
      this.verified() &&
      this.writesReady.value &&
      !this.revoking.value
    )
      this.target.value = app;
  };

  private async revoke(userId: string, clientId: string, signal: AbortSignal) {
    try {
      const outcome = await this.auth.coordinateSensitive(async () => {
        const session = await this.auth.getSession(signal);
        if (signal.aborted || !session.ok || session.value?.user_id !== userId || !this.verified())
          return;
        return revokeApplication(this.fetcher, userId, clientId, signal);
      }, signal);
      if (outcome.ok) return outcome.value;
      if (!signal.aborted && outcome.code === "write_coordination_unavailable")
        this.writesReady.value = false;
      return undefined;
    } catch {
      return undefined;
    }
  }

  confirm = async () => {
    const target = this.target.value;
    this.target.value = undefined;
    const userId = this.userId;
    if (!target || !userId || this.revoking.value || !this.writesReady.value || !this.verified())
      return;
    this.notice.value = undefined;
    this.revoking.value = true;
    this.request?.abort();
    const request = new AbortController();
    this.request = request;
    const notice = await this.revoke(userId, target.client_id, request.signal);
    if (request.signal.aborted) return;
    this.request = undefined;
    this.revoking.value = false;
    if (!notice) {
      if (this.writesReady.value) this.notice.value = "failed";
      return;
    }
    // A lost response calls for a fresh inventory, never a second revocation.
    // 响应丢失时只重新查询列表，不重发撤销请求。
    await this.load(false, notice);
  };
}

export function useApplications(userId: () => string, writesReady: Ref<boolean | undefined>) {
  const apps = new ApplicationsController(getAuthClient(), writesReady);
  const foreground = () => {
    if (document.visibilityState === "visible") void apps.foreground();
  };
  const restore = (event: PageTransitionEvent) => {
    if (event.persisted) void apps.start(userId(), true);
  };
  onMounted(() => {
    watch(userId, (id) => void apps.start(id), { immediate: true, flush: "sync" });
    window.addEventListener("focus", foreground);
    document.addEventListener("visibilitychange", foreground);
    window.addEventListener("pagehide", apps.stop);
    window.addEventListener("pageshow", restore);
  });
  onBeforeUnmount(() => {
    window.removeEventListener("focus", foreground);
    document.removeEventListener("visibilitychange", foreground);
    window.removeEventListener("pagehide", apps.stop);
    window.removeEventListener("pageshow", restore);
    apps.stop();
  });
  return apps;
}
