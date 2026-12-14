import { expect, test } from "bun:test";
import { type AuthClient, type AuthSnapshot, createAuthClient } from "../auth/session/client";
import type { AccountOverview, AccountReply } from "./client";
import type { ProfileInput } from "./profile";
import { AccountController } from "./use-account";

const id = (login: string) =>
  login === "member"
    ? "4ebd5cc3-83e4-437f-92ab-505adaee1148"
    : "1c522af0-4333-48a2-bec8-4eb15d7f0292";

function overview(version: number, bio = "", login = "member"): AccountOverview {
  return {
    account: {
      id: id(login),
      login_name: login,
      status: "active",
      created_at: "2026-01-01T00:00:00Z",
      authentication_method: "passkey",
    },
    profile: {
      avatar_style: "default",
      display_name: login,
      version,
      bio,
      updated_at: "2026-01-01T00:00:00Z",
    },
    membership: null,
  };
}

const snapshot = (user: string, profileRevision?: number): AuthSnapshot => ({
  status: "authenticated",
  identity: { user_id: id(user), user, label: user },
  needsReconciliation: false,
  profileRevision,
});
const accountReply = (value: AccountOverview) => ({ ok: true as const, value });

function harness() {
  let current: AuthSnapshot = { status: "unknown", identity: null, needsReconciliation: false };
  let listen: ((next: AuthSnapshot) => void) | undefined;
  let verifies = 0;
  let notifications = 0;
  let stops = 0;
  const requests: AbortSignal[] = [];
  let accountRequest: (signal: AbortSignal) => Promise<AccountReply<AccountOverview>> = async () =>
    accountReply(overview(1));
  const writes: ProfileInput[] = [];
  let put: ConstructorParameters<typeof AccountController>[2] = async () => ({
    ok: false,
    code: "unavailable",
  });
  function publish(next: AuthSnapshot) {
    current = next;
    listen?.(current);
  }
  const auth = Object.assign(createAuthClient(), {
    getSnapshot: () => current,
    start: () => () => {
      stops += 1;
    },
    refreshIdentityAfterProfileUpdate: async () => {
      notifications += 1;
    },
    subscribe: (listener) => {
      listen = listener;
      return () => {
        listen = undefined;
      };
    },
    getSession: async () => {
      verifies += 1;
      publish(current);
      return { ok: true, value: current.identity } as const;
    },
  } satisfies Partial<AuthClient>);
  const controller = new AccountController(
    auth,
    (signal) => {
      requests.push(signal);
      return accountRequest(signal);
    },
    (input, signal) => {
      writes.push(input);
      if (!put) throw new Error("Missing writer");
      return put(input, signal);
    },
  );
  controller.start();
  return {
    controller,
    publish,
    requests,
    writes,
    readWith(next: typeof accountRequest) {
      accountRequest = next;
    },
    writeWith(next: typeof put) {
      put = next;
    },
    get verifies() {
      return verifies;
    },
    get notifications() {
      return notifications;
    },
    get stops() {
      return stops;
    },
  };
}

async function tick() {
  for (let i = 0; i < 16; i++) await Promise.resolve();
}

async function startReady() {
  const test = harness();
  test.publish(snapshot("member"));
  await tick();
  expect(test.controller.status.value).toBe("ready");
  return test;
}

function changeBio(controller: AccountController, bio: string) {
  const current = controller.draft.value;
  if (!current) throw new Error("Missing draft");
  current.bio = bio;
}

test("explicit retry gets the authoritative profile and merges concurrent retry clicks", async () => {
  const h = await startReady();
  h.readWith(async () => ({ ok: false, code: "unavailable" }));
  h.publish(snapshot("member"));
  await tick();
  expect(h.controller.status.value).toBe("unavailable");
  h.readWith(async () => accountReply(overview(2, "fresh")));
  await Promise.all([h.controller.retry(), h.controller.retry()]);
  expect(h.requests).toHaveLength(3);
  expect(h.verifies).toBe(1);
  expect(h.controller.status.value).toBe("ready");
  expect(h.controller.info.value?.profile.bio).toBe("fresh");
});

test("overlapping verified reads coalesce but a new profile invalidation supersedes stale reads", async () => {
  const h = await startReady();
  const late = Promise.withResolvers<AccountReply<AccountOverview>>();
  h.readWith(() => late.promise);
  h.publish(snapshot("member"));
  h.publish(snapshot("member"));
  await tick();
  expect(h.requests).toHaveLength(2);
  expect(h.controller.refreshing.value).toBe(true);
  expect(h.controller.status.value).toBe("ready");

  h.readWith(async () => accountReply(overview(2, "fresh")));
  h.publish(snapshot("member", 1));
  await tick();
  expect(h.requests[1]?.aborted).toBe(true);
  late.resolve(accountReply(overview(1, "stale")));
  await tick();
  expect(h.controller.info.value?.profile.bio).toBe("fresh");
});

test("a newly confirmed account never inherits an older account's response or draft", async () => {
  const h = await startReady();
  changeBio(h.controller, "private draft");
  const late = Promise.withResolvers<AccountReply<AccountOverview>>();
  h.readWith(() => late.promise);
  h.publish(snapshot("member"));
  await tick();
  h.readWith(async () => accountReply(overview(1, "other", "another")));
  h.publish(snapshot("another"));
  expect(h.controller.draft.value).toBeUndefined();
  await tick();
  late.resolve(accountReply(overview(1, "stale")));
  await tick();
  expect(h.controller.info.value?.profile.bio).toBe("other");
  expect(h.controller.draft.value?.bio).toBe("other");

  h.publish({ status: "guest", identity: null, needsReconciliation: false });
  expect(h.controller.info.value).toBeUndefined();
  expect(h.controller.draft.value).toBeUndefined();
  h.controller.dispose();
  expect(h.stops).toBe(1);
});

test("a refreshed version retains draft and resubmits only following an explicit draft decision", async () => {
  const h = await startReady();
  changeBio(h.controller, "my local text");
  const server = overview(2, "another text");
  server.profile.avatar_style = "ocean";
  h.readWith(async () => accountReply(server));
  h.publish(snapshot("member", 1));
  await tick();
  expect(h.controller.conflictReady.value).toBe(true);
  expect(h.controller.draft.value?.bio).toBe("my local text");
  await h.controller.save();
  expect(h.writes).toHaveLength(0);

  h.controller.keepDraft();
  expect(h.controller.conflict.value).toBe(false);
  expect(h.controller.draft.value?.avatar_style).toBe("ocean");
  h.writeWith(async (input) => ({
    ok: true,
    value: { ...server.profile, ...input, version: 3 },
  }));
  await h.controller.save();
  expect(h.writes).toEqual([
    { display_name: "member", bio: "my local text", avatar_style: "ocean", version: 2 },
  ]);
  expect(h.controller.notice.value).toBe("saved");
  expect(h.notifications).toBe(1);
});

test("a server conflict cannot be accepted until a fresh response supplies the newer version", async () => {
  const h = await startReady();
  changeBio(h.controller, "my draft");
  const pending = Promise.withResolvers<AccountReply<AccountOverview>>();
  h.readWith(() => pending.promise);
  h.writeWith(async () => ({ ok: false, code: "conflict" }));
  await h.controller.save();
  expect(h.controller.conflict.value).toBe(true);
  expect(h.controller.conflictReady.value).toBe(false);
  h.controller.acceptLatest();
  expect(h.controller.draft.value?.bio).toBe("my draft");
  pending.resolve(accountReply(overview(2, "winner")));
  await tick();
  h.controller.acceptLatest();
  expect(h.controller.draft.value?.bio).toBe("winner");
  expect(h.controller.conflict.value).toBe(false);
});

test("an uncertain write rereads server data without retrying the mutation", async () => {
  const h = await startReady();
  changeBio(h.controller, "draft");
  await h.controller.save();
  await tick();
  expect(h.controller.notice.value).toBe("saveUncertain");
  expect(h.writes).toHaveLength(1);
  expect(h.controller.dirty.value).toBe(true);

  h.readWith(async () => accountReply(overview(2, "draft")));
  await h.controller.retry();
  expect(h.controller.notice.value).toBe("saved");
  expect(h.controller.dirty.value).toBe(false);
  expect(h.writes).toHaveLength(1);
});

test("disposal cancels a pending read and prevents late publication", async () => {
  const h = await startReady();
  const pending = Promise.withResolvers<AccountReply<AccountOverview>>();
  h.readWith(() => pending.promise);
  h.publish(snapshot("member"));
  await tick();
  h.controller.dispose();
  expect(h.requests.at(-1)?.aborted).toBe(true);
  pending.resolve(accountReply(overview(2, "late")));
  await tick();
  expect(h.controller.info.value).toBeUndefined();
  expect(h.controller.draft.value).toBeUndefined();
});

test("matching login text cannot attach another UUID's profile to the verified account", async () => {
  const h = await startReady();
  const other = overview(2, "another account's private biography");
  other.account.id = id("another");
  h.readWith(async () => accountReply(other));
  h.publish(snapshot("member", 1));
  await tick();
  expect(h.controller.status.value).toBe("unavailable");
  expect(h.controller.info.value).toBeUndefined();
  expect(h.controller.draft.value).toBeUndefined();
  h.controller.dispose();
});
