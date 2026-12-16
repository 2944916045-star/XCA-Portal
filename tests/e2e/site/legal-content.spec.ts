import { expect, test } from "@playwright/test";
import { acknowledgePreview } from "../support/entry";

test.beforeEach(acknowledgePreview);

for (const [path, zhTitle, enTitle, enHeading] of [
  ["/privacy", "隐私政策", "Privacy Policy", "1. Scope and controller"],
  ["/terms", "服务条款", "Terms of Service", "1. Acceptance"],
]) {
  test(`renders Markdown and switches language in place on ${path}`, async ({ page }) => {
    await page.emulateMedia({ reducedMotion: "reduce" });
    const response = await page.goto(path);
    expect(response?.status()).toBe(200);
    await expect(page.getByRole("heading", { level: 1, name: zhTitle })).toBeVisible();
    await expect(page.locator(".legal-meta")).toHaveText(/^最后修订：\d{4}-\d{2}-\d{2}$/);
    const revision = (await page.locator(".legal-meta").textContent())?.split("：")[1];
    await expect(page.locator(".legal-page")).toContainText("真实姓名");
    const summary = page.getByTestId("legal-summary");
    await expect(summary).toHaveClass(/\bui-card\b/);
    await expect(summary).toHaveAttribute("data-surface", "solid");
    await expect(summary.locator("blockquote")).toHaveCount(0);
    await expect(summary.getByRole("heading", { name: "TL;DR · 简明摘要" })).toBeVisible();
    await expect(summary.getByRole("listitem")).toHaveCount(path === "/privacy" ? 5 : 6);
    await expect(page.locator(".legal-page").getByRole("note")).toHaveCount(0);

    await page.getByRole("radio", { name: "English", exact: true }).click();
    await expect(page.getByRole("heading", { level: 1, name: enTitle })).toBeVisible();
    await expect(
      page.getByRole("heading", { level: 2, name: enHeading, exact: true }),
    ).toBeVisible();
    await expect(page.locator(".legal-meta")).toHaveText(`Last revised: ${revision}`);
    await expect(page.locator(".legal-page")).toContainText(/real name/i);
    await expect(summary.getByRole("heading", { name: "TL;DR · At a Glance" })).toBeVisible();
    await expect(summary.getByRole("listitem")).toHaveCount(path === "/privacy" ? 5 : 6);
    await expect(page.getByRole("heading", { name: "TL;DR · 简明摘要" })).toHaveCount(0);
    await expect(page.locator(".legal-page").getByRole("note")).toHaveCount(0);
  });
}
