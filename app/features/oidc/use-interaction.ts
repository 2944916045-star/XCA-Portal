import { onBeforeUnmount, onMounted, ref, shallowRef, watch } from "vue";
import { type Router, useRouter } from "vue-router";
import { type AuthSnapshot, getAuthClient } from "../auth/session/client";
import {
  currentRequest,
  decide,
  type Interaction,
  type InteractionKind,
  interactionPath,
  loadInteraction,
} from "./interaction";
import { type ReauthAction, ReauthForm } from "./use-reauth";

type Failure = "invalid" | "failed" | "blocked";
type View = Interaction | Failure | "loading" | "submitting" | "unavailable";
type Flow = { request: string; life: AbortController; userId?: string };

class InteractionController {
  readonly view = shallowRef<View>("loading");
  readonly writesReady = ref<boolean>();
  readonly reauth = new ReauthForm();
  private readonly auth = getAuthClient();
  private flow: Flow | undefined;
  private reading: AbortController | undefined;
  private unsubscribe: (() => void) | undefined;
  private stop: (() => void) | undefined;

  constructor(
    private readonly kind: InteractionKind,
    private readonly router: Router,
  ) {}

  start() {
    this.unsubscribe = this.auth.subscribe(this.sessionChanged);
    this.stop = this.auth.start();
    void this.auth.canCoordinateWrites().then((ready) => {
      if (this.stop) this.writesReady.value = ready;
    });
    window.addEventListener("pagehide", this.leave);
    window.addEventListener("pageshow", this.restore);
    this.arrive();
  }

  dispose() {
    window.removeEventListener("pagehide", this.leave);
    window.removeEventListener("pageshow", this.restore);
    this.unsubscribe?.();
    this.stop?.();
    this.stop = undefined;
    this.leave();
  }

  private stopReading() {
    this.reading?.abort();
    this.reading = undefined;
  }

  private clear(view: View) {
    this.stopReading();
    this.reauth.clear();
    this.flow?.life.abort();
    this.flow = undefined;
    this.view.value = view;
  }

  private finish(failure: Failure) {
    const request = this.flow?.request;
    this.clear(failure);
    if (request && currentRequest(this.kind) !== request) return;
    const { pathname, hash, search } = window.location;
    if (pathname === interactionPath(this.kind) && (hash || search))
      void this.router.replace(pathname);
  }

  private leave = () => {
    if (this.flow) this.clear(this.view.value === "submitting" ? "failed" : "loading");
  };

  private restore = (event: PageTransitionEvent) => {
    if (!event.persisted) return;
    if (this.view.value === "failed") this.finish("failed");
    else this.arrive();
  };

  arrive = () => {
    this.leave();
    if (window.location.pathname !== interactionPath(this.kind)) {
      this.view.value = "invalid";
      return;
    }
    const request = currentRequest(this.kind);
    if (!request) {
      if (this.view.value !== "failed" && this.view.value !== "blocked") this.finish("invalid");
      return;
    }
    this.flow = { request, life: new AbortController() };
    void this.refresh();
  };

  refresh = async () => {
    const flow = this.flow;
    if (!flow || this.view.value === "submitting") return;
    this.view.value = "loading";
    const snapshot = this.auth.getSnapshot();
    if (snapshot.status === "checking") return;
    const { signal } = flow.life;
    try {
      if (!snapshot.needsReconciliation) {
        await this.auth.revalidateSession();
        return;
      }
      const result = await this.auth.coordinateSensitive(
        () => this.auth.getSession(signal),
        signal,
      );
      if (signal.aborted || result.ok) return;
      if (result.code === "write_coordination_unavailable") this.finish("blocked");
      else this.view.value = "unavailable";
    } catch (error) {
      if (!signal.aborted) throw error;
    }
  };

  private sessionChanged = (snapshot: AuthSnapshot) => {
    const flow = this.flow;
    if (!flow || this.view.value === "submitting") return;
    if (
      snapshot.status === "checking" ||
      snapshot.status === "unknown" ||
      snapshot.status === "error" ||
      snapshot.needsReconciliation
    ) {
      this.stopReading();
      this.reauth.clear();
      this.view.value =
        snapshot.status === "error" || snapshot.needsReconciliation ? "unavailable" : "loading";
      return;
    }
    const userId = snapshot.identity?.user_id ?? "";
    if (flow.userId !== undefined && flow.userId !== userId) {
      this.finish("invalid");
      return;
    }
    if (this.reading || this.reauth.pending.value) return;
    flow.userId = userId;
    // Returning from email rechecks the request without discarding an active code challenge.
    // 从邮箱回到页面时重新核对请求，保留当前验证码流程。
    if (typeof this.view.value === "string" || this.view.value.status !== "reauth")
      this.view.value = "loading";
    void this.load(flow.request, userId);
  };

  private async load(request: string, userId: string) {
    this.reading = new AbortController();
    const { signal } = this.reading;
    try {
      const result = await loadInteraction({ request, userId, kind: this.kind }, signal);
      if (signal.aborted || currentRequest(this.kind) !== request) return;
      if (result === "invalid") this.finish(result);
      else if (result === "login") window.location.replace(`/#oidc=${request}`);
      else {
        if (typeof result === "string" || result.status !== "reauth") this.reauth.clear();
        this.view.value = result;
      }
    } catch (error) {
      if (!signal.aborted) throw error;
    } finally {
      if (this.reading?.signal === signal) this.reading = undefined;
    }
  }

  prove = async (action: ReauthAction) => {
    const flow = this.flow;
    const details = this.view.value;
    if (
      !flow ||
      typeof details === "string" ||
      details.status !== "reauth" ||
      !this.writesReady.value ||
      currentRequest(this.kind) !== flow.request
    )
      return;
    this.stopReading();
    const context = { request: flow.request, kind: this.kind, userId: details.user_id };
    const result = await this.reauth.run(context, action);
    if (!result || flow !== this.flow || details !== this.view.value) return;
    if (result !== "verified") return this.finish(result);
    this.reauth.clear();
    this.view.value = "loading";
    await this.load(context.request, context.userId);
  };

  submit = async (allow: boolean) => {
    const flow = this.flow;
    const details = this.view.value;
    if (!flow || typeof details === "string" || !this.writesReady.value) return;
    const {
      request,
      life: { signal },
    } = flow;
    if ((details.status === "reauth" && allow) || currentRequest(this.kind) !== request) return;
    this.view.value = "submitting";
    this.stopReading();
    this.reauth.clear();
    const context = { request, kind: this.kind, userId: details.user_id };
    try {
      const result = await decide(context, allow, signal);
      if (!signal.aborted && result !== "leaving") this.finish(result);
    } catch (error) {
      if (!signal.aborted) throw error;
    }
  };
}

export function useInteraction(kind: InteractionKind) {
  const router = useRouter();
  const controller = new InteractionController(kind, router);
  onMounted(() => {
    controller.start();
    watch(router.currentRoute, controller.arrive, { flush: "sync" });
  });
  onBeforeUnmount(() => controller.dispose());
  return controller;
}
