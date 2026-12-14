const KEY = "xca-auth-invalidate-v1";

export const passkeyInventoryEvents = new EventTarget();
export const PASSKEY_INVENTORY_CHANGED = "passkey-inventory-invalidated";
export const PERMISSIONS_CHANGED = "permissions-invalidated";
export const permissionEvents = new EventTarget();
const permissionBroadcast = new EventTarget();

export function invalidatePermissions(): void {
  permissionEvents.dispatchEvent(new Event(PERMISSIONS_CHANGED));
  permissionBroadcast.dispatchEvent(new Event(PERMISSIONS_CHANGED));
}

function refreshPermissions(): void {
  permissionEvents.dispatchEvent(new Event(PERMISSIONS_CHANGED));
}

function refreshPasskeyInventory(): void {
  passkeyInventoryEvents.dispatchEvent(new Event(PASSKEY_INVENTORY_CHANGED));
}

export interface TabSync {
  notifyPasskeyInventory(): void;
  notify(uncertain: boolean, profileChanged?: boolean): void;
  stop(): void;
}

export function startTabSync(
  createChannel: (() => BroadcastChannel) | undefined,
  browser: Pick<Window, "addEventListener" | "removeEventListener"> | undefined,
  storage: Pick<Storage, "setItem"> | undefined,
  reconcile: (uncertain: boolean, profileChanged?: boolean) => void,
): TabSync {
  let channel: BroadcastChannel | undefined;
  function publish(message: object, kind: string) {
    try {
      if (channel) {
        channel.postMessage(message);
        return;
      }
    } catch {
      // Fall through to the credential-free storage event.
      // 失败后改用不包含凭据的存储事件。
    }
    try {
      storage?.setItem(KEY, `${kind}:${crypto.randomUUID()}`);
    } catch {
      // Foreground refresh remains available when storage is blocked.
      // 存储不可用时仍可在回到前台后更新。
    }
  }
  const receiveMessage = (event: MessageEvent) => {
    const data: unknown = event.data;
    if (typeof data !== "object" || data === null || !("type" in data)) return;
    if (data.type === "profile-invalidated") reconcile(false, true);
    else if (data.type === PASSKEY_INVENTORY_CHANGED) refreshPasskeyInventory();
    else if (data.type === PERMISSIONS_CHANGED) refreshPermissions();
    else if (data.type === "invalidate") reconcile("uncertain" in data && data.uncertain === true);
  };
  const receiveStorage = (event: StorageEvent) => {
    if (event.key !== KEY || !event.newValue) return;
    if (event.newValue.startsWith("profile:")) reconcile(false, true);
    else if (event.newValue.startsWith("passkey:")) refreshPasskeyInventory();
    else if (event.newValue.startsWith("permissions:")) refreshPermissions();
    else if (event.newValue.startsWith("pending:") || event.newValue.startsWith("settled:"))
      reconcile(event.newValue.startsWith("pending:"));
  };
  try {
    channel = createChannel?.();
    channel?.addEventListener("message", receiveMessage);
  } catch {
    channel = undefined;
  }
  const broadcastPermissions = () => publish({ type: PERMISSIONS_CHANGED }, "permissions");
  permissionBroadcast.addEventListener(PERMISSIONS_CHANGED, broadcastPermissions);
  browser?.addEventListener("storage", receiveStorage);
  return {
    notify(uncertain, profileChanged) {
      if (profileChanged) publish({ type: "profile-invalidated" }, "profile");
      else publish({ type: "invalidate", uncertain }, uncertain ? "pending" : "settled");
    },
    notifyPasskeyInventory() {
      refreshPasskeyInventory();
      publish({ type: PASSKEY_INVENTORY_CHANGED }, "passkey");
    },
    stop() {
      permissionBroadcast.removeEventListener(PERMISSIONS_CHANGED, broadcastPermissions);
      browser?.removeEventListener("storage", receiveStorage);
      channel?.removeEventListener("message", receiveMessage);
      channel?.close();
    },
  };
}
