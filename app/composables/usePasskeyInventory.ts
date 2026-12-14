import { onBeforeUnmount, onMounted, shallowRef } from "vue";
import {
  getPasskeyWorkflow,
  type PasskeyManagementErrorCode,
  type PasskeySummary,
} from "~/features/auth/passkey/workflow";
import {
  PASSKEY_INVENTORY_CHANGED,
  passkeyInventoryEvents,
} from "~/features/auth/session/tab-sync";

type ErrorCode = PasskeyManagementErrorCode | undefined;

export function usePasskeyInventory(owner: () => string | undefined, enabled: () => boolean) {
  const credentials = shallowRef<PasskeySummary[]>();
  const state = shallowRef<"idle" | "loading" | "ready" | "unavailable">("idle");
  let pending: { owner: string; request: AbortController; result: Promise<ErrorCode> } | undefined;
  let foregroundAt = -Infinity;

  function reset() {
    pending?.request.abort();
    pending = undefined;
    credentials.value = undefined;
    state.value = "idle";
  }

  async function read(account: string, request: AbortController): Promise<ErrorCode> {
    const result = await getPasskeyWorkflow()
      .list(request.signal)
      .catch(() => ({ ok: false, code: "service_unavailable" }) as const);
    if (pending?.request !== request) return;
    pending = undefined;
    if (request.signal.aborted || owner() !== account || !enabled()) return;
    if (result.ok) {
      credentials.value = result.value;
      state.value = "ready";
      return;
    }
    credentials.value = undefined;
    state.value = "unavailable";
    return result.code;
  }

  function load(invalidated = false): Promise<ErrorCode> {
    const account = owner();
    if (!account || !enabled()) return Promise.resolve(undefined);
    if (!invalidated && pending?.owner === account) return pending.result;
    pending?.request.abort();
    const request = new AbortController();
    if (credentials.value === undefined) state.value = "loading";
    const result = read(account, request);
    pending = { owner: account, request, result };
    return result;
  }

  function foreground() {
    if (document.visibilityState !== "visible" || !owner() || !enabled()) return;
    const now = performance.now();
    if (now - foregroundAt < 250) return;
    foregroundAt = now;
    void load();
  }
  const invalidate = () => void load(true);

  onMounted(() => {
    window.addEventListener("focus", foreground);
    document.addEventListener("visibilitychange", foreground);
    passkeyInventoryEvents.addEventListener(PASSKEY_INVENTORY_CHANGED, invalidate);
  });
  onBeforeUnmount(() => {
    window.removeEventListener("focus", foreground);
    document.removeEventListener("visibilitychange", foreground);
    passkeyInventoryEvents.removeEventListener(PASSKEY_INVENTORY_CHANGED, invalidate);
    reset();
  });
  return { credentials, state, reset, load };
}
