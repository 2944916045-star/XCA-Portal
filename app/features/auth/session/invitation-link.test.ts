import { expect, test } from "bun:test";
import { InvitationLink, listenForInvitationLinks } from "./invitation-link";

const token = `${"a_".repeat(21)}-`;

function open(path: string) {
  const location = Object.assign(new URL(path, "https://portal.example"), {
    replace(url: string) {
      location.href = url;
    },
  });
  const replacements: unknown[] = [];
  const browser = Object.assign(new EventTarget(), {
    location,
    history: {
      replaceState(state: unknown, _unused: string, url?: string | URL | null) {
        replacements.push([state, url]);
        if (url) location.href = String(url);
      },
    },
  });
  let current: InvitationLink | null | undefined;
  const stop = listenForInvitationLinks(browser, (link) => {
    if (link) expect(location.hash).toBe("");
    current = link;
  });
  return { browser, replacements, current: () => current, stop };
}

test("an invitation is removed before handoff and consumed only once", () => {
  const page = open(`/#invite=${token}`);
  expect(page.replacements).toEqual([[null, "https://portal.example/"]]);
  const link = page.current();
  expect(JSON.stringify(link)).not.toContain(token);
  expect(link?.take()).toBe(token);
  expect(link?.take()).toBeUndefined();
  page.stop();
});

test("scrub malformed or misplaced invitations without accepting them or changing normal anchors", () => {
  for (const path of [
    "/#invite=",
    `/#invite=${token.slice(1)}`,
    `/#invite=${token}A`,
    `/#invite=${token.slice(1)}+`,
    `/#invite=${token}%`,
    `/#invite=${token}&invite=${token}`,
    `/#email=ignored&invite=${token}`,
    `/#invite%3D${token}`,
    `/#Invite=${token}`,
    `/account#invite=${token}`,
    `/?other=1#invite=${token}`,
  ]) {
    const page = open(path);
    expect(page.browser.location.hash).toBe("");
    expect(page.current()).toBe(path.startsWith("/account") ? undefined : null);
    expect(JSON.stringify(page.replacements)).not.toContain(token);
    page.stop();
  }
  const anchor = open("/#xca-terminal");
  expect(anchor.browser.location.hash).toBe("#xca-terminal");
  expect(anchor.replacements).toEqual([]);
  anchor.stop();
});

test("same-document navigation, page hide and disposal invalidate outstanding handles", () => {
  const page = open(`/#invite=${token}`);
  const previous = page.current();
  const navigate = () => {
    page.browser.location.hash = `#invite=${"b".repeat(43)}`;
    page.browser.dispatchEvent(new Event("popstate"));
    return page.current();
  };
  const next = navigate();
  expect(previous?.take()).toBeUndefined();
  expect(next?.pending).toBe(true);
  page.browser.dispatchEvent(new Event("pagehide"));
  expect(next?.take()).toBeUndefined();
  expect(page.current()).toBeUndefined();
  const latest = navigate();
  expect(latest?.pending).toBe(true);
  page.stop();
  expect(latest?.take()).toBeUndefined();
  expect(navigate()).toBeUndefined();
});

test("guest refresh preserves a link but an identity or uncertain session discards it permanently", () => {
  const guest = { status: "guest", identity: null, needsReconciliation: false } as const;
  for (const snapshot of [
    { ...guest, needsReconciliation: true },
    { ...guest, status: "error" },
    {
      ...guest,
      status: "authenticated",
      identity: {
        user_id: "4ebd5cc3-83e4-437f-92ab-505adaee1148",
        user: "member",
        label: "Member",
      },
    },
  ] as const) {
    const link = new InvitationLink(token);
    link.sync({ ...guest, status: "checking" });
    link.sync(guest);
    expect(link.pending).toBe(true);
    link.sync(snapshot);
    link.sync(guest);
    expect(link.take()).toBeUndefined();
  }
});
