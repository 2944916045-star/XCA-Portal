import { describe, expect, test } from "bun:test";
import { createAuthClient } from "../auth/session/client";
import { type EffectivePermissions, type PermissionResult, parsePermissions } from "./client";
import { PermissionController } from "./controller";

const firstId = "4ebd5cc3-83e4-437f-92ab-505adaee1148";
const secondId = "1c522af0-4333-48a2-bec8-4eb15d7f0292";
const global = { type: "global" } as const;
const member: EffectivePermissions = {
  user_id: firstId,
  roles: [{ role: "membership_admin", scope: global }],
  permissions: [
    "membership.read",
    "membership.status.manage",
    "department.assignment.manage",
    "invitation.read",
    "invitation.create",
    "invitation.revoke",
    "audit.membership.read",
  ],
};
const activity: EffectivePermissions = {
  user_id: firstId,
  roles: [{ role: "activity_admin", scope: global }],
  permissions: [
    "activity.manage",
    "activity.publish",
    "activity.registration.manage",
    "activity.attendance.manage",
    "activity.audit.read",
  ],
};
const access: EffectivePermissions = {
  user_id: secondId,
  roles: [{ role: "access_admin", scope: global }],
  permissions: [
    "rbac.catalog.read",
    "rbac.assignment.read",
    "rbac.assignment.grant",
    "rbac.assignment.revoke",
    "audit.rbac.read",
  ],
};

const admin: EffectivePermissions = {
  user_id: secondId,
  roles: [...member.roles, ...activity.roles, ...access.roles],
  permissions: [...member.permissions, ...activity.permissions, ...access.permissions],
};

function session(id: string | null) {
  return Response.json({ identity: id ? { user_id: id, user: "member", label: "Member" } : null });
}

describe("permissions responses", () => {
  test("accepts only an identified subject and the exact union of its global roles", () => {
    const union = {
      user_id: firstId,
      roles: [...member.roles, ...activity.roles],
      permissions: [...member.permissions, ...activity.permissions],
    };
    expect(parsePermissions(union)).toEqual(union);
    expect(parsePermissions(admin)).toEqual(admin);
    expect(parsePermissions(access)).toBeUndefined();
    for (const partial of [member, activity]) {
      expect(
        parsePermissions({
          user_id: secondId,
          roles: [...access.roles, ...partial.roles],
          permissions: [...access.permissions, ...partial.permissions],
        }),
      ).toBeUndefined();
    }
    const empty = { user_id: firstId, roles: [], permissions: [] };
    expect(parsePermissions(empty)).toEqual(empty);
    for (const user_id of [undefined, null, "member", "not-a-uuid"]) {
      expect(parsePermissions({ ...member, user_id })).toBeUndefined();
    }
    expect(parsePermissions({ ...member, permissions: admin.permissions })).toBeUndefined();
    const duplicate = { ...member, roles: [...member.roles, ...member.roles] };
    expect(parsePermissions(duplicate)).toBeUndefined();
    const privateRole = { role: "membership_admin", scope: { type: "global", id: "private" } };
    expect(parsePermissions({ ...member, roles: [privateRole] })).toBeUndefined();
  });
});

test("a silent cookie switch during a permissions read cannot publish another subject's grants", async () => {
  let cookie = firstId;
  const auth = createAuthClient({ fetch: async () => session(cookie) });
  await auth.getSession();
  const controller = new PermissionController(
    auth,
    () => firstId,
    async () => ({
      status: "ready",
      value: cookie === firstId ? member : admin,
    }),
  );
  controller.start();
  await controller.refresh();
  expect(controller.can("membership.read", global)).toBe(true);

  const verified = Promise.withResolvers<void>();
  const stop = auth.subscribe(() => verified.resolve());
  const checking = controller.refresh();
  expect(controller.can("membership.read", global)).toBe(false);
  await verified.promise;
  cookie = secondId;
  await checking;
  expect(controller.state.value).toEqual({ status: "unavailable" });
  expect(controller.can("rbac.assignment.grant", global)).toBe(false);
  await controller.refresh();
  expect(auth.getSnapshot().identity?.user_id).toBe(secondId);
  expect(controller.can("rbac.assignment.grant", global)).toBe(false);
  stop();
  controller.dispose();
});

test("concurrent refreshes share verification and cancellation fences old reads across owners and disposal", async () => {
  let owner = firstId;
  const verification = Promise.withResolvers<Response>();
  let nextSession = async () => session(firstId);
  const auth = createAuthClient({ fetch: () => nextSession() });
  await auth.getSession();
  const stale = Promise.withResolvers<PermissionResult>();
  const entered = Promise.withResolvers<AbortSignal>();
  let read = async (_signal: AbortSignal): Promise<PermissionResult> => ({
    status: "ready",
    value: member,
  });
  const controller = new PermissionController(
    auth,
    () => owner,
    (signal) => read(signal),
  );
  controller.start();
  await controller.refresh();
  nextSession = () => verification.promise;
  read = async (signal) => {
    entered.resolve(signal);
    return stale.promise;
  };
  const first = controller.refresh(true);
  expect(controller.refresh(true)).toBe(first);
  expect(controller.can("membership.read", global)).toBe(false);
  verification.resolve(session(firstId));
  const staleSignal = await entered.promise;
  nextSession = async () => session(secondId);
  await auth.getSession();
  expect(staleSignal.aborted).toBe(true);
  owner = secondId;
  read = async () => ({ status: "ready", value: admin });
  controller.reconcile();
  await controller.refresh();
  stale.resolve({ status: "ready", value: member });
  await first;
  expect(controller.state.value).toEqual({ status: "ready", value: admin });
  expect(controller.can("membership.read", global)).toBe(true);
  expect(controller.can("rbac.assignment.grant", global)).toBe(true);

  const pending = Promise.withResolvers<PermissionResult>();
  const started = Promise.withResolvers<AbortSignal>();
  read = async (signal) => {
    started.resolve(signal);
    return pending.promise;
  };
  const late = controller.refresh();
  const signal = await started.promise;
  controller.dispose();
  expect(signal.aborted).toBe(true);
  pending.resolve({ status: "ready", value: admin });
  await late;
  expect(controller.can("rbac.assignment.grant", global)).toBe(false);
});

test("expiry, permission failures, unknown sessions and logout cannot reuse a grant", async () => {
  let now = 0;
  let reply = () => session(firstId);
  const auth = createAuthClient({ fetch: async () => reply() });
  await auth.getSession();
  let result: PermissionResult = { status: "ready", value: member };
  const controller = new PermissionController(
    auth,
    () => firstId,
    async () => result,
    () => now,
  );
  controller.start();
  await controller.refresh();
  expect(controller.can("membership.read", global)).toBe(true);
  now += 5 * 60_000;
  expect(controller.can("membership.read", global)).toBe(false);
  for (const status of ["unavailable", "denied", "unauthenticated"] as const) {
    result = { status };
    await controller.refresh();
    expect(controller.state.value.status).toBe(status);
    expect(controller.can("membership.read", global)).toBe(false);
  }
  result = { status: "ready", value: member };
  await controller.refresh();
  expect(controller.can("membership.read", global)).toBe(true);
  reply = () => new Response(null, { status: 503 });
  await controller.refresh();
  expect(controller.can("membership.read", global)).toBe(false);
  reply = () => session(null);
  await auth.getSession();
  expect(controller.state.value.status).toBe("unauthenticated");
  controller.dispose();
});

test("foreground checks keep the verified view without extending expiry or masking invalidation", async () => {
  let now = 0;
  const auth = createAuthClient({ fetch: async () => session(firstId) });
  await auth.getSession();
  const pending = Promise.withResolvers<PermissionResult>();
  const started = Promise.withResolvers<AbortSignal>();
  let reads = 0;
  const controller = new PermissionController(
    auth,
    () => firstId,
    async (signal) => {
      if (++reads === 2) {
        started.resolve(signal);
        return pending.promise;
      }
      return { status: "ready", value: reads === 1 ? activity : member };
    },
    () => now,
  );
  controller.start();
  await controller.refresh();
  const check = controller.foreground();
  const signal = await started.promise;
  expect(controller.foreground()).toBe(check);
  expect(controller.can("activity.manage", global)).toBe(true);
  now += 5 * 60_000;
  expect(controller.can("activity.manage", global)).toBe(false);
  const invalidated = controller.refresh(true);
  expect(signal.aborted).toBe(true);
  expect(controller.state.value.status).toBe("loading");
  await invalidated;
  pending.resolve({ status: "ready", value: activity });
  await check;
  expect(controller.can("activity.manage", global)).toBe(false);
  expect(controller.can("membership.read", global)).toBe(true);
  controller.dispose();
});

test("a late focus response cannot restore invitations after the locked check sees another account", async () => {
  const focus = Promise.withResolvers<Response>();
  const started = Promise.withResolvers<void>();
  let next = async () => session(firstId);
  const auth = createAuthClient({ fetch: () => next() });
  await auth.getSession();
  const controller = new PermissionController(
    auth,
    () => firstId,
    async () => ({ status: "ready", value: member }),
  );
  controller.start();
  try {
    await controller.refresh();
    expect(controller.can("invitation.create", global)).toBe(true);
    next = () => {
      started.resolve();
      return focus.promise;
    };
    const background = controller.foreground();
    await started.promise;
    next = async () => session(secondId);
    const checked = await auth.coordinateSensitive(() => auth.getSession());
    expect(checked).toMatchObject({ ok: true, value: { ok: true, value: { user_id: secondId } } });
    focus.resolve(session(firstId));
    await background;
    expect(auth.getSnapshot().identity?.user_id).toBe(secondId);
    expect(controller.can("invitation.create", global)).toBe(false);
  } finally {
    controller.dispose();
  }
});

test("a pending local sign-out removes grants before the logout response", async () => {
  const logout = Promise.withResolvers<Response>();
  const entered = Promise.withResolvers<void>();
  const auth = createAuthClient({
    fetch: async (url) => {
      if (!url.endsWith("/logout")) return session(firstId);
      entered.resolve();
      return logout.promise;
    },
  });
  await auth.getSession();
  const controller = new PermissionController(
    auth,
    () => firstId,
    async () => ({
      status: "ready",
      value: member,
    }),
  );
  controller.start();
  await controller.refresh();
  expect(controller.can("membership.read", global)).toBe(true);
  const signingOut = auth.logout();
  await entered.promise;
  expect(controller.can("membership.read", global)).toBe(false);
  logout.resolve(new Response(null, { status: 204 }));
  await signingOut;
  expect(controller.state.value.status).toBe("unauthenticated");
  controller.dispose();
});

test("a same-subject invalidation discards an older read even if the revoked grant arrives last", async () => {
  const auth = createAuthClient({ fetch: async () => session(firstId) });
  await auth.getSession();
  const old = Promise.withResolvers<PermissionResult>();
  const started = Promise.withResolvers<AbortSignal>();
  let revoked = false;
  const controller = new PermissionController(
    auth,
    () => firstId,
    async (signal) => {
      if (revoked)
        return { status: "ready", value: { user_id: firstId, roles: [], permissions: [] } };
      started.resolve(signal);
      return old.promise;
    },
  );
  controller.start();
  const previous = controller.refresh();
  const signal = await started.promise;
  revoked = true;
  await controller.refresh(true);
  expect(signal.aborted).toBe(true);
  old.resolve({ status: "ready", value: member });
  await previous;
  expect(controller.state.value).toEqual({
    status: "ready",
    value: { user_id: firstId, roles: [], permissions: [] },
  });
  expect(controller.can("membership.read", global)).toBe(false);
  controller.dispose();
});

test("a retry from an unknown session settles only after the restored owner's permission read", async () => {
  let available = false;
  const auth = createAuthClient({
    fetch: async () => (available ? session(firstId) : Response.json({}, { status: 503 })),
  });
  const controller = new PermissionController(
    auth,
    () => firstId,
    async () => ({
      status: "ready",
      value: member,
    }),
  );
  controller.start();
  await controller.refresh();
  expect(controller.can("membership.read", global)).toBe(false);
  available = true;
  await controller.refresh();
  expect(controller.can("membership.read", global)).toBe(true);
  controller.dispose();
});
