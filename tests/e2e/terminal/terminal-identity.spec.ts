import { expect, test } from "@playwright/test";
import { acknowledgePreview } from "../support/entry";

test.beforeEach(acknowledgePreview);

test("whoami reuses a fresh identity but respects sign-out from another tab", async ({ page }) => {
  let checks = 0;
  let signedIn = true;
  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.route("**/api/v1/auth/session", (route) => {
    checks += 1;
    return route.fulfill({
      json: {
        identity: signedIn
          ? {
              user_id: "4ebd5cc3-83e4-437f-92ab-505adaee1148",
              user: "member",
              label: "Portal Member",
            }
          : null,
      },
    });
  });
  await page.goto("/");
  const command = page.locator("#xca-command-input");
  const prompt = page.locator(".xca-terminal-prompt").last();
  const identity = page.getByText("member / Portal Member", { exact: true });
  await expect(prompt).toContainText("member");
  const before = checks;
  for (let index = 1; index <= 2; index++) {
    await command.fill("whoami");
    await command.press("Enter");
    await expect(identity).toHaveCount(index);
  }
  expect(checks).toBe(before);

  signedIn = false;
  await page.evaluate(() => {
    const peer = new BroadcastChannel("xca-auth");
    peer.postMessage({ type: "invalidate", uncertain: false });
    peer.close();
  });
  await expect(prompt).toContainText("guest");
  expect(checks).toBeGreaterThan(before);
  await command.fill("whoami");
  await command.press("Enter");
  await expect(page.getByText(/guest \/ (访客模式|Guest mode)/)).toBeVisible();
  await expect(identity).toHaveCount(2);
});
