import { expect, test } from "@playwright/test";
import { acknowledgePreview } from "../support/entry";

test.beforeEach(acknowledgePreview);

test("the terminal recalls login before and after refresh without restarting authentication", async ({
  page,
}) => {
  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.route("**/api/v1/auth/session", (route) =>
    route.fulfill({ json: { identity: null } }),
  );
  await page.route("**/api/v1/auth/passkeys/capabilities", (route) =>
    route.fulfill({ json: { authentication: false, management: false } }),
  );

  await page.goto("/");
  const command = page.locator("#xca-command-input");
  const methods = page.locator(".xca-terminal-menu [data-menu-item]");
  await command.fill("login");
  await command.press("Enter");
  await expect(methods.first()).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(methods).toHaveCount(0);
  await expect(command).toBeEnabled();
  await command.fill("");
  await command.press("ArrowUp");
  await expect(command).toHaveValue("login");

  await page.reload();
  await expect(methods).toHaveCount(0);
  await command.fill("");
  await command.press("ArrowUp");
  await expect(command).toHaveValue("login");
});

test("terminal refresh restores transcript and command history in the same tab", async ({
  page,
}) => {
  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.goto("/");
  const command = page.locator("#xca-command-input");
  const marker = "zca-terminal-refresh-marker";
  const transcript = page.locator(".xca-terminal-transcript");
  await command.fill(`echo ${marker}`);
  await command.press("Enter");
  await expect(transcript).toContainText(marker);
  await command.fill("cd /etc");
  await command.press("Enter");
  await expect(page.locator(".xca-terminal-prompt").last()).toContainText("/etc");

  await page.reload();
  await expect(transcript).toContainText(marker);
  await expect(page.locator(".xca-terminal-prompt").last()).toContainText("/etc");
  await command.fill("");
  await command.press("ArrowUp");
  await expect(command).toHaveValue("cd /etc");
  await command.fill("clear");
  await command.press("Enter");
  await expect(transcript).not.toContainText(marker);
  await page.reload();
  await expect(command).toBeVisible();
  await expect(transcript).not.toContainText(marker);
});
