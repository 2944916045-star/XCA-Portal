import { expect, test } from "bun:test";
import { PASSKEY_INVENTORY_CHANGED, passkeyInventoryEvents, startTabSync } from "./tab-sync";

test("Passkey inventory sync shares only invalidation and stays separate from auth state", () => {
  const sent: unknown[] = [];
  const auth: unknown[] = [];
  const events = new EventTarget();
  const channel = Object.assign(new EventTarget(), {
    postMessage: (value: unknown) => sent.push(value),
    close: () => undefined,
  });
  const sync = startTabSync(
    () => channel as unknown as BroadcastChannel,
    events as unknown as Window,
    undefined,
    (...values) => auth.push(values),
  );
  let refreshes = 0;
  const refresh = () => {
    refreshes += 1;
  };
  passkeyInventoryEvents.addEventListener(PASSKEY_INVENTORY_CHANGED, refresh);
  const notifyPeer = () =>
    channel.dispatchEvent(
      new MessageEvent("message", { data: { type: PASSKEY_INVENTORY_CHANGED } }),
    );
  try {
    sync.notifyPasskeyInventory();
    expect(sent).toEqual([{ type: PASSKEY_INVENTORY_CHANGED }]);
    expect(refreshes).toBe(1);
    notifyPeer();
    expect(refreshes).toBe(2);
    events.dispatchEvent(
      Object.assign(new Event("storage"), {
        key: "xca-auth-invalidate-v1",
        newValue: "passkey:peer-event",
      }),
    );
    expect(refreshes).toBe(3);
    expect(auth).toEqual([]);
    sync.stop();
    notifyPeer();
    expect(refreshes).toBe(3);
  } finally {
    sync.stop();
    passkeyInventoryEvents.removeEventListener(PASSKEY_INVENTORY_CHANGED, refresh);
  }
});
