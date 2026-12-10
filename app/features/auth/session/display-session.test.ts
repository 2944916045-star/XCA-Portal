import { expect, test } from "bun:test";
import { DisplaySession } from "./display-session";
import type { AuthSnapshot } from "./types";

const snapshot: AuthSnapshot = {
  status: "authenticated",
  identity: { user_id: "4ebd5cc3-83e4-437f-92ab-505adaee1148", user: "member", label: "Member" },
  needsReconciliation: false,
};

test("display identity expires after five seconds and does not cross session revisions", async () => {
  let now = 0;
  let requests = 0;
  const display = new DisplaySession(() => now);
  const fresh = async () => {
    requests += 1;
    return { ok: true, value: null } as const;
  };
  display.confirmed(3);
  now = 4_999;
  expect(await display.read(3, snapshot, undefined, fresh)).toEqual({
    ok: true,
    value: snapshot.identity,
  });
  expect(requests).toBe(0);
  expect(await display.read(4, snapshot, undefined, fresh)).toEqual({ ok: true, value: null });
  expect(
    await display.read(3, { ...snapshot, needsReconciliation: true }, undefined, fresh),
  ).toEqual({ ok: true, value: null });
  now = 5_000;
  expect(await display.read(3, snapshot, undefined, fresh)).toEqual({ ok: true, value: null });
  expect(requests).toBe(3);
});

test("display reads respect Retry-After without replaying the previous identity", async () => {
  let now = 0;
  const display = new DisplaySession(() => now);
  display.confirmed(1);
  display.rejected({ ok: false, code: "rate_limited", retryAfterSeconds: 7 });
  const refresh = async () => ({ ok: true, value: null }) as const;
  now = 2_001;
  expect(await display.read(2, snapshot, undefined, refresh)).toEqual({
    ok: false,
    code: "rate_limited",
    retryAfterSeconds: 5,
  });
  now = 7_000;
  expect(await display.read(2, snapshot, undefined, refresh)).toEqual({ ok: true, value: null });
});
