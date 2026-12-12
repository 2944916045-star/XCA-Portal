import { onScopeDispose, ref, shallowRef, watch } from "vue";
import { useAdmin } from "./context";

export type ReadState = "idle" | "loading" | "ready" | "error" | "denied";

// Each consumer owns its query; a superseded completion can never publish into the new selection.
// 每个读取方持有自己的查询，过期结果不能写入新的筛选或账户。
export function useAdminQuery<T>(
  path: () => string | undefined,
  parse?: (raw: unknown) => T | undefined,
) {
  const admin = useAdmin();
  const data = shallowRef<T>();
  const state = ref<ReadState>("idle");
  let active: { path: string; controller: AbortController; task: Promise<void> } | undefined;
  let disposed = false;
  function clear() {
    active?.controller.abort();
    active = undefined;
    data.value = undefined;
    state.value = "idle";
  }
  async function load(url: string, controller: AbortController, current: () => boolean) {
    try {
      const reply = await admin.request(url, { signal: controller.signal });
      if (!current()) return;
      if (!reply.ok) {
        state.value = reply.status === 401 || reply.status === 403 ? "denied" : "error";
        return;
      }
      const raw: unknown = await reply.json();
      if (!current()) return;
      const value = parse ? parse(raw) : (raw as T);
      if (value == null) {
        state.value = "error";
        return;
      }
      data.value = value;
      state.value = "ready";
    } catch {
      if (current()) state.value = "error";
    } finally {
      if (active?.controller === controller) active = undefined;
    }
  }
  function refresh(): Promise<void> {
    const url = path();
    if (disposed || !url || !admin.live.value) {
      clear();
      return Promise.resolve();
    }
    if (active?.path === url) return active.task;
    clear();
    const controller = new AbortController();
    const owner = admin.actor.value;
    state.value = "loading";
    const current = () =>
      !controller.signal.aborted &&
      owner === admin.actor.value &&
      admin.live.value &&
      path() === url;
    const task = load(url, controller, current);
    active = { path: url, controller, task };
    return task;
  }
  watch(
    [admin.actor, admin.live, path],
    () => {
      clear();
      void refresh();
    },
    { immediate: true, flush: "sync" },
  );
  onScopeDispose(() => {
    disposed = true;
    clear();
  });
  return { data, state, refresh };
}
