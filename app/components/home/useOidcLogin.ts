import { onBeforeUnmount, onMounted, ref, watch } from "vue";
import { onBeforeRouteLeave } from "vue-router";
import { cancelAuthorization } from "~/features/oidc/interaction";
import type { TerminalSession } from "~/features/terminal/core/session";
import type { AuthGateway } from "~/features/terminal/core/types";

type Arrival = { request: string; cancelling: boolean; login?: AbortSignal };

function currentRequest() {
  const { pathname, search, hash } = window.location;
  if (pathname === "/" && !search) return /^#oidc=([A-Za-z0-9_-]{43})$/.exec(hash)?.[1];
}

export function useOidcLogin(session: TerminalSession) {
  const router = useRouter();
  const arrival = ref<Arrival>();
  const cancelFailed = ref(false);

  function active(flow: Arrival) {
    return arrival.value === flow && currentRequest() === flow.request;
  }
  function clear() {
    const login = arrival.value?.login;
    arrival.value = undefined;
    if (login && !login.aborted) session.cancel();
  }
  function capture() {
    clear();
    const request = currentRequest();
    if (!request) return;
    cancelFailed.value = false;
    arrival.value = { request, cancelling: false };
  }
  function restore(event: PageTransitionEvent) {
    if (event.persisted) capture();
  }
  onMounted(() => {
    watch(() => router.currentRoute.value.fullPath, capture, { immediate: true, flush: "sync" });
    window.addEventListener("pagehide", clear);
    window.addEventListener("pageshow", restore);
  });
  onBeforeRouteLeave(clear);
  onBeforeUnmount(() => {
    window.removeEventListener("pagehide", clear);
    window.removeEventListener("pageshow", restore);
    clear();
  });

  // Bind completion to this explicit login, never to a restored or cross-tab identity.
  // 只接续本次主动登录，不根据恢复的会话或其他标签页的身份跳转。
  function resumeAfterLogin(auth: AuthGateway): AuthGateway {
    return {
      ...auth,
      async login(ctx, signal) {
        const flow = arrival.value;
        if (flow) flow.login = signal;
        const result = await auth.login(ctx, signal);
        if (result.ok && !signal.aborted && flow && !flow.cancelling && active(flow)) {
          arrival.value = undefined;
          window.location.replace(`${window.location.origin}/auth/consent#${flow.request}`);
        }
        return result;
      },
    };
  }
  async function cancel() {
    const flow = arrival.value;
    if (!flow || flow.cancelling || !active(flow)) return;
    flow.cancelling = true;
    if (flow.login && !flow.login.aborted) session.cancel();
    try {
      await cancelAuthorization(flow.request);
    } catch {
      if (!active(flow)) return;
      clear();
      cancelFailed.value = true;
      await router.replace("/");
    }
  }
  return { arrival, cancel, cancelFailed, resumeAfterLogin };
}
