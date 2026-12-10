import { expect, spyOn, test } from "bun:test";
import { type AccountOverview, type AccountProfile, getAccount, updateProfile } from "./client";

const profile: AccountProfile = {
  display_name: "Member",
  bio: "",
  avatar_style: "default",
  updated_at: "2026-01-01T00:00:00Z",
  version: 1,
};

test("account decoding rejects versions outside the positive safe integer contract", async () => {
  const endpoint: AccountOverview = {
    account: {
      id: "4ebd5cc3-83e4-437f-92ab-505adaee1148",
      login_name: "member",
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

test("profile PUT sends the editing version and recognizes the documented conflict", async () => {
  const fetch = spyOn(globalThis, "fetch");
  try {
    const body = {
      display_name: "Member",
      avatar_style: "ocean",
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
  } finally {
    fetch.mockRestore();
  }
});
