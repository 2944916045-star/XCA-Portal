import { expect, spyOn, test } from "bun:test";
import {
  type AccountOverview,
  type AccountProfile,
  getAccount,
  requestProfileCode,
  updateProfile,
} from "./client";

const profile: AccountProfile = {
  real_name: "Member",
  login_name: "member",
  bio: "",
  avatar_style: "default",
  college: "",
  major: "",
  class_name: "",
  email: "member@example.test",
  updated_at: "2026-01-01T00:00:00Z",
  version: 1,
};

test("account decoding rejects versions outside the positive safe integer contract", async () => {
  const endpoint: AccountOverview = {
    account: {
      id: "4ebd5cc3-83e4-437f-92ab-505adaee1148",
      authentication_method: "passkey",
      status: "active",
      created_at: "2026-01-01T00:00:00Z",
    },
    membership: null,
    profile,
  };
  const fetch = spyOn(globalThis, "fetch");
  try {
    const signal = new AbortController().signal;
    for (const version of [undefined, 0, -1, 1.2, "1", Number.MAX_SAFE_INTEGER + 1]) {
      fetch.mockResolvedValueOnce(Response.json({ ...endpoint, profile: { ...profile, version } }));
      expect(await getAccount(signal)).toEqual({ ok: false, code: "unavailable" });
    }
    fetch.mockResolvedValueOnce(Response.json(endpoint));
    expect(await getAccount(signal)).toEqual({ ok: true, value: endpoint });
  } finally {
    fetch.mockRestore();
  }
});

test("profile code requests honor delivery and rate-limit cooldowns without retrying", async () => {
  const fetch = spyOn(globalThis, "fetch");
  try {
    const signal = new AbortController().signal;
    const request = { version: 3, target: "new", new_email: "next@example.test" } as const;
    const value = { flow_id: "a".repeat(32), expires_at: "2030-01-01T00:00:00Z" };
    fetch.mockResolvedValueOnce(
      Response.json(value, { status: 202, headers: { "Retry-After": "31" } }),
    );
    expect(await requestProfileCode(request, signal)).toEqual({
      ok: true,
      value,
      retryAfterSeconds: 31,
    });
    const [path, options] = fetch.mock.calls[0] ?? [];
    expect(path).toBe("/api/v1/account/profile/code");
    expect(options?.method).toBe("POST");
    expect(options?.body).toBe(JSON.stringify(request));
    fetch.mockResolvedValueOnce(
      Response.json(
        { error: { code: "rate_limited" } },
        {
          status: 429,
          headers: { "Retry-After": "17" },
        },
      ),
    );
    expect(await requestProfileCode(request, signal)).toEqual({
      ok: false,
      code: "rateLimited",
      retryAfterSeconds: 17,
    });
    fetch.mockResolvedValueOnce(Response.json({ ...value, flow_id: "" }, { status: 202 }));
    expect(await requestProfileCode(request, signal)).toEqual({ ok: false, code: "unavailable" });
    expect(fetch.mock.calls).toHaveLength(3);
  } finally {
    fetch.mockRestore();
  }
});

test("profile PUT sends the editing version and recognizes the documented conflict", async () => {
  const fetch = spyOn(globalThis, "fetch");
  try {
    const body = {
      real_name: "Member",
      login_name: "member",
      avatar_style: "ocean",
      college: "信息学院",
      major: "软件工程",
      class_name: "2015级1班",
      bio: "draft",
      version: 7,
    } as const;
    fetch.mockResolvedValueOnce(
      Response.json({ error: { code: "profile_version_conflict" } }, { status: 409 }),
    );
    const result = await updateProfile(body, new AbortController().signal);
    expect(result).toEqual({ ok: false, code: "conflict" });
    const [path, options] = fetch.mock.calls[0] ?? [];
    expect(path).toBe("/api/v1/account/profile");
    expect(options?.body).toBe(JSON.stringify(body));
    expect(options?.cache).toBe("no-store");
    expect(options?.method).toBe("PUT");
    fetch.mockResolvedValueOnce(
      Response.json({ error: { code: "login_name_unavailable" } }, { status: 409 }),
    );
    expect(await updateProfile(body, new AbortController().signal)).toEqual({
      ok: false,
      code: "loginUnavailable",
    });
    fetch.mockResolvedValueOnce(
      Response.json({ error: { code: "invalid_or_expired_code" } }, { status: 400 }),
    );
    expect(await updateProfile(body, new AbortController().signal)).toEqual({
      ok: false,
      code: "invalidCode",
    });
  } finally {
    fetch.mockRestore();
  }
});
