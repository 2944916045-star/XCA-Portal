import { type BrowserContext, expect, type Page } from "@playwright/test";
import type { components } from "../../../backend/api/openapi.generated";
import { acknowledgePreview } from "./entry";

type AccountCenter = components["schemas"]["AccountCenter"];
type ProfileUpdate = components["schemas"]["AccountProfileInput"];
export const loginName = "member-example";
export const member: AccountCenter = {
  account: {
    id: "db150477-8c7d-41a7-b5e5-c13e6bbfe112",
    status: "active",
    authentication_method: "passkey",
    created_at: "2026-01-01T00:00:00Z",
  },
  profile: {
    login_name: loginName,
    real_name: "Portal Member",
    bio: "A local browser fixture.",
    avatar_style: "ocean",
    college: "信息学院",
    major: "软件工程",
    class_name: "2016级2班",
    email: "member@example.test",
    updated_at: "2026-01-01T00:00:00Z",
    version: 1,
  },
  membership: {
    status: "active",
    joined_at: "2026-10-15T00:00:00Z",
    departments: [
      { slug: "hardware", name_zh: "硬件组", name_en: "Hardware" },
      { slug: "networks", name_zh: "网络组", name_en: "Networks" },
    ],
  },
};
export const alternate: AccountCenter = {
  account: {
    ...member.account,
    id: "25699a7b-00da-49ae-a2c2-538ce2c4029c",
  },
  profile: {
    ...member.profile,
    login_name: "alternate",
    real_name: "Alternate Member",
    bio: "Alternate profile",
    email: "alternate@example.test",
  },
  membership: null,
};
const unavailable = { error: { code: "service_unavailable" } };

function createState() {
  return {
    account: structuredClone(member) as AccountCenter | null,
    sessionDown: false,
    setupPending: false,
    profileDown: false,
    credentialDown: false,
    credentialPresent: true,
    loseSaveResponse: false,
    reads: 0,
    writes: [] as ProfileUpdate[],
    holdNextRead: undefined as
      | { started(): void; release: Promise<void>; sent(): void }
      | undefined,
  };
}

type FixtureState = ReturnType<typeof createState>;

async function mockAuthentication(context: BrowserContext, fixture: FixtureState) {
  await context.route("**/api/v1/auth/session", (route) => {
    if (fixture.sessionDown) return route.fulfill({ status: 503, json: unavailable });
    const current = fixture.account;
    return route.fulfill({
      json: {
        identity: current
          ? {
              user_id: current.account.id,
              user: current.profile.login_name,
              label: current.profile.login_name,
              ...(fixture.setupPending && current.membership?.status === "active"
                ? { profile_setup_required: true }
                : {}),
            }
          : null,
      },
    });
  });
  await context.route("**/api/v1/auth/logout", (route) => {
    fixture.account = null;
    return route.fulfill({ status: 204 });
  });
  await context.route("**/api/v1/auth/passkeys/capabilities", (route) =>
    route.fulfill({ json: { authentication: true, management: true } }),
  );
  await context.route("**/api/v1/auth/passkeys/revoke", (route) => {
    fixture.credentialPresent = false;
    return route.fulfill({ status: 204 });
  });
  await context.route("**/api/v1/auth/passkeys", (route) => {
    if (fixture.credentialDown) return route.fulfill({ status: 503, json: unavailable });
    return route.fulfill({
      json: {
        credentials: fixture.credentialPresent
          ? [
              {
                id: "47f376be-f0a4-4ab5-b034-ff63421df7f3",
                label: "Private credential label",
                created_at: "2026-01-01T00:00:00Z",
                last_used_at: null,
                backup_eligible: false,
                backup_state: false,
              },
            ]
          : [],
      },
    });
  });
}

async function mockAccount(context: BrowserContext, fixture: FixtureState) {
  await context.route("**/api/v1/account/permissions", (route) =>
    fixture.account
      ? route.fulfill({ json: { user_id: fixture.account.account.id, roles: [], permissions: [] } })
      : route.fulfill({ status: 401, json: { error: { code: "authentication_required" } } }),
  );
  await context.route("**/api/v1/account/me", async (route) => {
    const current = fixture.account;
    fixture.reads += 1;
    if (fixture.profileDown) return route.fulfill({ status: 503, json: unavailable });
    if (!current)
      return route.fulfill({ status: 401, json: { error: { code: "authentication_required" } } });
    const hold = fixture.holdNextRead;
    if (hold) {
      fixture.holdNextRead = undefined;
      hold.started();
      await hold.release;
      try {
        await route.fulfill({ json: current });
      } catch {
        // The application may intentionally abort a read from the previous account.
        // 应用可以主动取消上一账户的资料请求。
      } finally {
        hold.sent();
      }
      return;
    }
    return route.fulfill({ json: current });
  });
  await context.route("**/api/v1/account/profile", (route) => {
    const current = fixture.account;
    if (!current)
      return route.fulfill({ status: 401, json: { error: { code: "authentication_required" } } });
    const input: ProfileUpdate = route.request().postDataJSON();
    fixture.writes.push(input);
    if (input.version !== current.profile.version)
      return route.fulfill({ status: 409, json: { error: { code: "profile_version_conflict" } } });
    fixture.setupPending = false;
    current.profile = {
      login_name: input.login_name,
      real_name: input.real_name,
      avatar_style: input.avatar_style,
      bio: input.bio,
      college: input.college,
      major: input.major,
      class_name: input.class_name,
      email: input.new_email ?? current.profile.email,
      version: input.version + 1,
      updated_at: current.profile.updated_at,
    };
    if (fixture.loseSaveResponse) {
      fixture.loseSaveResponse = false;
      return route.abort("connectionreset");
    }
    return route.fulfill({ json: current.profile });
  });
}

export async function installAccountFixture(context: BrowserContext) {
  await acknowledgePreview({ context });
  const fixture = createState();
  await mockAuthentication(context, fixture);
  await mockAccount(context, fixture);
  return fixture;
}

export function center(page: Page) {
  return page.getByTestId("account-center");
}
export function accountNavigation(page: Page) {
  return page.getByRole("navigation", { name: /个人中心|Account center/ });
}
export function sectionsButton(page: Page) {
  return page.getByRole("button", { name: /^(栏目|Sections)$/ });
}
export function profileLink(page: Page) {
  return accountNavigation(page).getByRole("link", { name: /个人资料|Profile/ });
}
export function organizationLink(page: Page) {
  return accountNavigation(page).getByRole("link", { name: /学社归属|Organization/ });
}
export function securityLink(page: Page) {
  return accountNavigation(page).getByRole("link", { name: /账号安全|Security/ });
}
export function bio(page: Page) {
  return page.getByTestId("profile-bio");
}
export function name(page: Page) {
  return page.getByTestId("profile-real-name");
}
export function save(page: Page) {
  return page.getByTestId("profile-save");
}

export async function openAccount(page: Page) {
  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.goto("/account");
  await expect(center(page)).toHaveAttribute("data-status", "ready");
}

export async function openTwoEditors(context: BrowserContext, page: Page) {
  const peer = await context.newPage();
  await openAccount(page);
  await profileLink(page).click();
  await openAccount(peer);
  await profileLink(peer).click();
  return peer;
}

export function returnFocus(page: Page) {
  return page.evaluate(() => window.dispatchEvent(new Event("focus")));
}
