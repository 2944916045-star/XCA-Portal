import { expect, test } from "bun:test";
import type { AuthClient } from "../../../auth/session/client";
import { InvitationLink } from "../../../auth/session/invitation-link";
import { createTerminalAuth } from "../../client-auth";
import { TerminalSession } from "../../core/session";
import type { AuthGateway, TerminalServices } from "../../core/types";
import { terminalCommands } from "../index";

function sessionWith(auth: AuthGateway): TerminalSession {
  const services: TerminalServices = {
    auth,
    getLocale: () => "en",
    navigate: () => undefined,
    getTheme: () => "system",
    setTheme: () => undefined,
    replayIntro: () => undefined,
  };
  const session = new TerminalSession(services);
  for (const command of terminalCommands) session.registry.register(command);
  return session;
}

const identity = {
  user_id: "4ebd5cc3-83e4-437f-92ab-505adaee1148",
  user: "member",
  label: "Member",
};
const failure = { ok: false, code: "service_unavailable" } as const;

function client(): AuthClient {
  return {
    canCoordinateWrites: async () => true,
    refreshIdentityAfterProfileUpdate: async () => undefined,
    notifySessionChange: () => undefined,
    getSnapshot: () => ({ status: "guest", identity: null, needsReconciliation: false }),
    codeRetryAfter: () => 0,
    subscribe: () => () => undefined,
    start: () => () => undefined,
    getSession: async () => ({ ok: true, value: null }),
    revalidateSession: async () => ({ ok: true, value: null }),
    requestCode: async () => ({
      ok: true,
      value: { flow_id: "flow", expires_at: "2030-01-01T00:00:00Z" },
    }),
    verifyCode: async () => ({ ok: true, value: identity }),
    verifyPasskey: async () => ({ ok: false, code: "service_unavailable" }),
    coordinateSensitive: async <T>(task: () => Promise<T>) => ({
      ok: true,
      value: await task(),
    }),
    logout: async () => ({ ok: true, value: null }),
  };
}

async function tick() {
  for (let i = 0; i < 8; i++) await Promise.resolve();
}
function prompt(session: TerminalSession) {
  const interaction = session.interaction;
  if (interaction?.type !== "prompt") throw new Error("Expected prompt");
  return interaction;
}

function menu(session: TerminalSession) {
  const interaction = session.interaction;
  if (interaction?.type !== "menu") throw new Error("Expected menu");
  return interaction;
}

test("login keeps invitation and OTP out of transcript, history, draft and completion", async () => {
  const api = client();
  let sentInvitation = "";
  let sentCode = "";
  api.requestCode = async (input) => {
    sentInvitation = input.invitation ?? "";
    return { ok: true, value: { flow_id: "flow", expires_at: "2030-01-01T00:00:00Z" } };
  };
  api.verifyCode = async (input) => {
    sentCode = input.code;
    return { ok: true, value: identity };
  };
  const session = sessionWith(createTerminalAuth(api));
  const work = session.execute("login");
  await tick();
  menu(session).select("invitation");
  await tick();
  prompt(session).submit("member@example.test");
  await tick();
  expect(prompt(session).kind).toBe("secret");
  prompt(session).submit("private-invitation");
  await tick();
  expect(prompt(session).kind).toBe("otp");
  prompt(session).submit("123456");
  await work;
  expect(sentInvitation).toBe("private-invitation");
  expect(sentCode).toBe("123456");
  expect(session.identity().user).toBe("member");
  const visible = JSON.stringify([session.entries, session.history]);
  expect(visible).not.toContain("private-invitation");
  expect(visible).not.toContain("123456");
  expect(visible).not.toContain("member@example.test");
  expect(session.history).toEqual(["login"]);
  expect(session.draft).toBe("");
  expect(session.complete("log")).not.toContain("login");
});

test("a link asks for the invited email directly and only sends after confirmation", async () => {
  const api = client();
  const token = "a".repeat(43);
  const link = new InvitationLink(token);
  const requests: unknown[] = [];
  const request = api.requestCode;
  api.requestCode = (input, signal) => {
    requests.push(input);
    return request(input, signal);
  };
  const session = sessionWith(createTerminalAuth(api, () => link));
  const login = session.execute("login");
  await tick();
  expect(prompt(session).kind).toBe("email");
  expect(requests).toEqual([]);
  prompt(session).submit(" member@example.test ");
  await tick();
  expect(requests).toEqual([{ email: "member@example.test", invitation: token }]);
  expect(link.pending).toBe(false);
  expect(prompt(session).kind).toBe("otp");
  prompt(session).submit("123456");
  await login;
  expect(session.identity().user).toBe("member");
  expect(JSON.stringify([session.draft, session.history, session.entries])).not.toContain(token);
  expect(session.history).toEqual(["login"]);
});

test("a mistyped activation code can be corrected without requesting another email", async () => {
  const api = client();
  const flows: string[] = [];
  api.verifyCode = async ({ flow_id, code }) => {
    flows.push(flow_id);
    return code === "123456"
      ? { ok: true, value: identity }
      : { ok: false, code: "invalid_or_expired_code" };
  };
  const link = new InvitationLink("a".repeat(43));
  const session = sessionWith(createTerminalAuth(api, () => link));
  const login = session.execute("login");
  await tick();
  prompt(session).submit("member@example.test");
  await tick();
  prompt(session).submit("654321");
  await tick();
  expect(prompt(session).kind).toBe("otp");
  expect(prompt(session).error).toContain("invalid or expired");
  expect(session.identity().user).toBe("guest");
  prompt(session).submit("123456");
  await login;
  expect(flows).toEqual(["flow", "flow"]);
  expect(session.identity().user).toBe("member");
  expect(JSON.stringify([session.entries, session.history])).not.toContain("654321");
});

test("cancelling either step of linked activation restores manual invitation entry", async () => {
  for (const step of ["email", "otp"] as const) {
    const api = client();
    const link = new InvitationLink("a".repeat(43));
    const session = sessionWith(createTerminalAuth(api, () => link));
    const login = session.execute("login");
    await tick();
    if (step === "otp") {
      prompt(session).submit("member@example.test");
      await tick();
    }
    expect(prompt(session).kind).toBe(step);
    session.cancel();
    await login;
    expect(link.pending).toBe(false);
    const retry = session.execute("login");
    await tick();
    menu(session).select("invitation");
    await tick();
    prompt(session).submit("member@example.test");
    await tick();
    expect(prompt(session).kind).toBe("secret");
    session.cancel();
    await retry;
  }
});

test("cancellation clears a link even before the session check settles", async () => {
  const api = client();
  const pending = Promise.withResolvers<{ ok: true; value: null }>();
  api.getSession = () => pending.promise;
  const link = new InvitationLink("a".repeat(43));
  const session = sessionWith(createTerminalAuth(api, () => link));
  const login = session.execute("login");
  session.cancel();
  expect(link.take()).toBeUndefined();
  pending.resolve({ ok: true, value: null });
  await login;
  expect(session.interaction).toBeNull();
});

test("invalidating a link at the email prompt never sends OTP or takes a replacement", async () => {
  const api = client();
  let requests = 0;
  api.requestCode = async () => {
    requests++;
    return failure;
  };
  let current = new InvitationLink("a".repeat(43));
  const session = sessionWith(createTerminalAuth(api, () => current));
  const login = session.execute("login");
  await tick();
  current.clear();
  current = new InvitationLink("b".repeat(43));
  prompt(session).submit("member@example.test");
  await login;
  expect(requests).toBe(0);
  expect(current.pending).toBe(true);
  api.logout = async () => failure;
  await session.execute("logout");
  expect(current.pending).toBe(false);
});

test("login records only its canonical name, never supplied arguments", async () => {
  const session = sessionWith(createTerminalAuth(client()));
  await session.execute("login never-store-this");
  expect(session.history).toEqual([]);
  expect(JSON.stringify(session.entries)).not.toContain("never-store-this");

  const work = session.execute("LOGIN");
  session.cancel();
  await work;
  expect(session.history).toEqual(["login"]);
  await session.execute("xca history");
  expect(JSON.stringify(session.entries)).toContain("login");
});

test("failed identity queries and logout preserve identity; confirmed guest clears it", async () => {
  const api = client();
  api.getSession = async () => ({ ok: true, value: identity });
  const session = sessionWith(createTerminalAuth(api));
  await session.execute("whoami");
  expect(session.identity().user).toBe("member");
  api.getSession = async () => failure;
  await session.execute("whoami");
  expect(session.identity().user).toBe("member");
  expect(JSON.stringify(session.entries)).toContain("Authentication service is unavailable");
  api.logout = async () => failure;
  await session.execute("logout");
  expect(session.identity().user).toBe("member");
  api.getSession = async () => ({ ok: true, value: null });
  await session.execute("whoami");
  expect(session.identity().user).toBe("guest");
});

test("verification errors stay public and a repeated login does not repeat the welcome", async () => {
  const api = client();
  api.verifyCode = async () => ({ ok: false, code: "invalid_or_expired_code" });
  const session = sessionWith(createTerminalAuth(api));
  async function login() {
    const work = session.execute("login");
    await tick();
    menu(session).select("existing");
    await tick();
    prompt(session).submit("member@example.test");
    await tick();
    prompt(session).submit("123456");
    await work;
  }
  await login();
  expect(session.identity().user).toBe("guest");
  expect(JSON.stringify(session.entries)).toContain("The code is invalid or expired.");
  api.verifyCode = async () => ({ ok: true, value: identity });
  await login();
  api.getSession = async () => ({ ok: true, value: identity });
  await session.execute("login");
  expect(session.interaction).toBeNull();
  expect(JSON.stringify(session.entries)).toContain("Signed in as Member.");
  expect(JSON.stringify(session.entries).match(/Welcome, Member/g)?.length).toBe(1);
  await session.execute("logout");
  expect(session.identity().user).toBe("guest");
});

test("a newer identity notification is not overwritten by an older query", async () => {
  const api = client();
  const pending = Promise.withResolvers<{ ok: true; value: typeof identity }>();
  api.getSession = () => pending.promise;
  const session = sessionWith(createTerminalAuth(api));
  const work = session.execute("whoami");
  session.syncIdentity({ user: "newer", label: "Newer" });
  pending.resolve({ ok: true, value: identity });
  await work;
  expect(session.identity().user).toBe("newer");
});

test("cancelling login prevents a late response from changing identity", async () => {
  const api = client();
  const pending = Promise.withResolvers<{ ok: true; value: typeof identity }>();
  api.verifyCode = () => pending.promise;
  const session = sessionWith(createTerminalAuth(api));
  const work = session.execute("login");
  await tick();
  menu(session).select("existing");
  await tick();
  prompt(session).submit("member@example.test");
  await tick();
  prompt(session).submit("123456");
  await tick();
  session.cancel();
  await work;
  pending.resolve({ ok: true, value: identity });
  await tick();
  expect(session.identity().user).toBe("guest");
  expect(JSON.stringify(session.entries)).not.toContain("Welcome, Member");
});

test("ordinary, login and OTP deadlines interrupt their respective work", async () => {
  const original = globalThis.setTimeout;
  const timers: { delay: number; fire: () => void }[] = [];
  globalThis.setTimeout = ((callback: () => void, delay: number) => {
    timers.push({ delay, fire: callback });
    return 0;
  }) as typeof setTimeout;
  try {
    const session = sessionWith(createTerminalAuth(client()));
    session.registry.register({
      name: "slow",
      summary: "",
      usage: "slow",
      execute: () => Promise.withResolvers<undefined>().promise,
    });
    const slow = session.execute("slow");
    expect(timers.at(-1)?.delay).toBe(30_000);
    timers.at(-1)?.fire();
    await slow;
    const login = session.execute("login");
    expect(timers.at(-1)?.delay).toBe(12 * 60_000);
    await tick();
    menu(session).select("existing");
    await tick();
    prompt(session).submit("member@example.test");
    await tick();
    expect(timers.at(-1)?.delay).toBe(8 * 60_000);
    timers.at(-1)?.fire();
    await login;
    expect(session.running).toBe(false);
    expect(session.interaction).toBeNull();
    const expiredLogin = session.execute("login");
    expect(timers.at(-1)?.delay).toBe(12 * 60_000);
    timers.at(-1)?.fire();
    await expiredLogin;
    expect(session.interaction).toBeNull();
  } finally {
    globalThis.setTimeout = original;
  }
});

test("unavailable write coordination keeps terminal identity reads available without starting login", async () => {
  const api = client();
  api.canCoordinateWrites = async () => false;
  api.requestCode = async () => {
    throw new Error("OTP must not be sent");
  };
  const session = sessionWith(createTerminalAuth(api));
  await session.execute("login");
  expect(session.interaction).toBeNull();
  expect(JSON.stringify(session.entries)).toContain(
    "cannot safely coordinate account changes between tabs",
  );
  api.getSession = async () => ({ ok: true, value: identity });
  await session.execute("whoami");
  expect(session.identity().user).toBe("member");
});
