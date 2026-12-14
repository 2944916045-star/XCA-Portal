import { expect, it } from "bun:test";
import { createAuthClient } from "./client";

const identity = { user: "member", label: "Member" };

async function usingWindow(value: object, check: () => Promise<void>) {
  const original = Object.getOwnPropertyDescriptor(globalThis, "window");
  Object.defineProperty(globalThis, "window", { configurable: true, value });
  try {
    await check();
  } finally {
    if (original) Object.defineProperty(globalThis, "window", original);
    else Reflect.deleteProperty(globalThis, "window");
  }
}

for (const browser of [
  { name: "missing API", value: { navigator: {} } },
  { name: "insecure context", value: { isSecureContext: false, navigator: {} } },
  {
    name: "API denied by policy",
    value: {
      navigator: {
        locks: {
          request: async () => {
            throw new DOMException("Denied", "SecurityError");
          },
        },
      },
    },
  },
]) {
  it(`keeps account reads available and reports blocked writes: ${browser.name}`, async () => {
    await usingWindow(browser.value, async () => {
      const paths: string[] = [];
      const client = createAuthClient({
        fetch: async (path) => {
          paths.push(path);
          return Response.json({ identity });
        },
      });
      expect(await client.canCoordinateWrites()).toBe(false);
      expect(await client.getSession()).toEqual({ ok: true, value: identity });
      const blocked = { ok: false, code: "write_coordination_unavailable" } as const;
      expect(await client.requestCode({ email: "member@example.invalid" })).toEqual(blocked);
      expect(await client.verifyCode({ flow_id: "opaque", code: "012345" })).toEqual(blocked);
      expect(
        await client.coordinateSensitive(async () => {
          throw new Error("must not write");
        }),
      ).toEqual(blocked);
      expect(await client.logout()).toEqual(blocked);
      expect(paths).toEqual(["/api/v1/auth/session"]);
      expect(client.getSnapshot()).toMatchObject({ status: "authenticated", identity });
    });
  });
}

it("fails closed when an initially operational lock manager later rejects acquisition", async () => {
  await usingWindow(
    {
      navigator: {
        locks: {
          request: async (
            _name: string,
            options: LockOptions | (() => unknown),
            callback?: () => unknown,
          ) => {
            if (typeof options === "object" && options.ifAvailable) return callback?.();
            throw new DOMException("Denied", "SecurityError");
          },
        },
      },
    },
    async () => {
      const client = createAuthClient({
        fetch: async () => {
          throw new Error("must not write");
        },
      });
      expect(await client.canCoordinateWrites()).toBe(true);
      expect(await client.logout()).toEqual({ ok: false, code: "write_coordination_unavailable" });
      expect(await client.canCoordinateWrites()).toBe(false);
    },
  );
});
