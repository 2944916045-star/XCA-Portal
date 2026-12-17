import { expect, test } from "@playwright/test";
import { SITE } from "../../../app/config/site";
import zh from "../../../app/i18n/locales/zh-CN.json" with { type: "json" };

test.use({ reducedMotion: "reduce" });

test("the preview notice stays dismissed across reloads until its copy changes", async ({
  page,
}) => {
  await page.goto("/");
  const notice = page.getByRole("dialog", { name: zh["preview.title"] });
  await expect(notice).toContainText("Shenshijun");
  await expect(notice).toContainText("XCA 计算机学社");
  const issue = notice.getByRole("link", { name: zh["preview.issue"] });
  const dismiss = notice.getByRole("button", { name: zh["preview.dismiss"] });
  await expect(issue).toHaveAttribute(
    "href",
    `${SITE.links.repository}/issues/new?template=bug_report.yml`,
  );
  await expect(issue).toHaveAttribute("target", "_blank");

  for (const width of [1440, 390, 320]) {
    await page.setViewportSize({ width, height: 800 });
    const [link, button] = await Promise.all([issue.boundingBox(), dismiss.boundingBox()]);
    if (!link || !button) throw new Error("Both notice actions must be visible");
    expect(Math.abs(link.y - button.y)).toBeLessThan(1);
    expect(Math.abs(link.height - button.height)).toBeLessThan(1);
  }

  await page.keyboard.press("Escape");
  await expect(notice).toBeHidden();
  await expect(page.locator(".site-preview-notice")).toBeAttached();
  await page.getByRole("tab", { name: zh["nav.about"], exact: true }).click();
  await expect(page).toHaveURL(/\/about$/);
  await expect(notice).toBeHidden();
  await page.reload();
  await expect(notice).toBeHidden();
  await expect(page.locator(".site-preview-notice")).toHaveCount(0);

  await page.evaluate(() => localStorage.setItem("xca-preview-notice", "stale"));
  await page.reload();
  await expect(notice).toBeVisible();
  await dismiss.click();
  await expect(notice).toBeHidden();
  await expect(page.locator(".site-preview-notice")).toBeAttached();
  await page.reload();
  await expect(notice).toBeHidden();
});
