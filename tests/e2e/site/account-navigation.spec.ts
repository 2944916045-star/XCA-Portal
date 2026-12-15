import { expect, type Page, test } from "@playwright/test";
import { SITE } from "../../../app/config/site";
import { installAccountFixture } from "../support/account-center";

const tabs = (page: Page) => page.locator(".site-navigation [role=tab]");

test("a guest keeps the account out of the navigation tabs and the header controls", async ({
  page,
  context,
}) => {
  const fixture = await installAccountFixture(context);
  fixture.account = null;
  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.goto("/about");
  await expect(tabs(page)).toHaveCount(SITE.navigation.length);
  await expect(page.locator(".site-header-wrap")).toHaveAttribute("data-xca-account", "guest");
  // The preferences cluster only carries language and theme; no sign-in action remains.
  // 偏好控件只保留语言与主题，不再有登录入口。
  await expect(page.locator(".site-controls a")).toHaveCount(0);
});

test("a signed-in visitor gains the account tab and loses it after signing out", async ({
  page,
  context,
}) => {
  const fixture = await installAccountFixture(context);
  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.goto("/about");
  const account = tabs(page).last();
  await expect(tabs(page)).toHaveCount(SITE.navigation.length + 1);
  await expect(account).toHaveText(/个人中心|Account/);
  // The joining tab arrives through the shared presence entrance, not as a hard insert.
  // 新加入的标签经由共享出现动效入场，而不是硬插入。
  await expect(account).toHaveClass(/nv-appear/);
  await expect(page.locator(".site-header-wrap")).toHaveAttribute("data-xca-account", "member");

  await account.click();
  await expect(page).toHaveURL(/\/account$/);
  await expect(page.getByTestId("account-center")).toHaveAttribute("data-status", "ready");

  fixture.account = null;
  await page.reload();
  await expect(tabs(page)).toHaveCount(SITE.navigation.length);
});
