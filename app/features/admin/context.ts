import {
  type ComputedRef,
  computed,
  type InjectionKey,
  inject,
  onBeforeUnmount,
  provide,
  type ShallowRef,
  shallowRef,
  watch,
} from "vue";
import type { MessageKey } from "~/i18n";
import type { Fetcher } from "../auth/session/http";
import { invalidatePermissions } from "../auth/session/tab-sync";
import type { Permission } from "../authorization/client";
import type { PermissionController } from "../authorization/controller";
import { forSubject } from "../authorization/subject-fetch";
import { adminModules, allowsModule } from "./modules";

export interface AdminContext {
  actor: ComputedRef<string>;
  live: ComputedRef<boolean>;
  can(permission: Permission): boolean;
  refresh(): Promise<void>;
  request: Fetcher;
  notice: ShallowRef<MessageKey | undefined>;
  notify(owner: string, key: MessageKey): void;
  changed(): void;
}

function adminContext(actor: ComputedRef<string>, controller: PermissionController) {
  const notice = shallowRef<MessageKey>();
  const can = (permission: Permission) => controller.can(permission, { type: "global" });
  const live = computed(
    () => !!actor.value && adminModules.some((item) => allowsModule(item.name, can)),
  );
  let lifetime = new AbortController();
  const reset = () => {
    lifetime.abort();
    lifetime = new AbortController();
  };
  watch([actor, live], reset, { flush: "sync" });
  watch(
    actor,
    () => {
      notice.value = undefined;
    },
    { flush: "sync" },
  );
  const refresh = () => controller.refresh(true);
  onBeforeUnmount(() => lifetime.abort());
  const request: Fetcher = async (path, init) => {
    const owner = actor.value;
    if (!live.value || !owner) throw new DOMException("Unavailable subject", "AbortError");
    const signals = [lifetime.signal, AbortSignal.timeout(12_000)];
    if (init?.signal) signals.push(init.signal);
    const signal = AbortSignal.any(signals);
    const reply = await forSubject(fetch, owner)(path, { ...init, signal });
    signal.throwIfAborted();
    if (
      (init?.method ?? "GET") === "GET" &&
      (reply.status === 401 ||
        (reply.status === 403 &&
          (
            await reply
              .clone()
              .json()
              .catch(() => null)
          )?.error?.code === "permission_denied"))
    ) {
      void refresh();
    }
    return reply;
  };
  function notify(owner: string, key: MessageKey) {
    if (owner && owner === actor.value) notice.value = key;
  }
  return {
    actor,
    live,
    can,
    refresh,
    request,
    notice,
    notify,
    changed: invalidatePermissions,
  };
}

const key: InjectionKey<AdminContext> = Symbol("admin-context");
export function provideAdmin(actor: ComputedRef<string>, controller: PermissionController) {
  const ctx = adminContext(actor, controller);
  provide(key, ctx);
  return ctx;
}
export function useAdmin() {
  const ctx = inject(key);
  if (!ctx) throw new Error("Admin context required");
  return ctx;
}
