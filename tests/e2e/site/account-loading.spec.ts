import { expect, test } from "@playwright/test";
import { center, installAccountFixture, member } from "../support/account-center";

// Sample both layers in one DOM update, independent of the renderer's frame rate.
// 在同一批 DOM 更新中采样两层，避免依赖渲染帧率。
function sampleCrossfade(host: Element) {
  const frames: number[][] = [];
  const observer = new MutationObserver(() => {
    if (host.getAttribute("aria-busy") !== "false") return;
    observer.disconnect();
    const layers = ["skeleton", "content"].map((key) =>
      host.querySelector(`:scope > .account-reveal__${key}`),
    );
    const animations = layers.flatMap((layer) => layer?.getAnimations() ?? []);
    for (const fraction of [0.25, 0.75]) {
      for (const animation of animations) {
        animation.pause();
        animation.currentTime = Number(animation.effect?.getComputedTiming().duration) * fraction;
      }
      frames.push(layers.map((layer) => (layer ? Number(getComputedStyle(layer).opacity) : 0)));
    }
    for (const animation of animations) animation.play();
  });
  observer.observe(host, { attributes: true, attributeFilter: ["aria-busy"] });
  return frames;
}

test("the account skeleton holds the workspace in place and fades while the overview appears", async ({
  page,
  context,
}) => {
  const fixture = await installAccountFixture(context);
  const started = Promise.withResolvers<void>();
  const release = Promise.withResolvers<void>();
  const sent = Promise.withResolvers<void>();
  fixture.holdNextRead = { started: started.resolve, release: release.promise, sent: sent.resolve };
  await page.emulateMedia({ reducedMotion: "no-preference" });
  await page.goto("/account");
  await started.promise;
  const region = center(page).locator(".workspace-main .account-reveal").first();
  const skeleton = region.locator(":scope > .account-reveal__skeleton");
  const main = center(page).locator(".workspace-main");
  const before = await main.boundingBox();
  try {
    await expect(skeleton).toBeVisible();
    await expect(region).toHaveAttribute("aria-busy", "true");
    await expect(center(page)).not.toContainText(member.profile.real_name);
    await expect(center(page).locator(".workspace-sidebar")).toBeVisible();
    await expect(center(page).getByRole("link")).toHaveCount(0);
    await expect(skeleton.locator(".account-facts > div > *").first()).toBeVisible();
    const sample = await region.evaluateHandle(sampleCrossfade);
    release.resolve();
    await sent.promise;
    await expect(page.getByTestId("account-identity")).toContainText(member.profile.real_name);
    const [early, late] = await sample.jsonValue();
    expect(early?.[0]).toBeGreaterThan(0.5);
    expect(early?.[1]).toBeGreaterThan(0);
    expect(early?.[1]).toBeLessThan(0.5);
    expect(late?.[0]).toBeGreaterThan(0);
    expect(late?.[0]).toBeLessThan(0.5);
    expect(late?.[1]).toBeGreaterThan(0.5);
  } finally {
    release.resolve();
  }
  await expect(skeleton).toHaveCount(0);
  await expect(region).toHaveAttribute("aria-busy", "false");
  const after = await main.boundingBox();
  expect(after?.x).toBe(before?.x);
  expect(after?.width).toBe(before?.width);
});

test("authorized apps keep the toolbar and replace a slow read with an empty state without motion", async ({
  page,
  context,
}) => {
  await installAccountFixture(context);
  await page.setViewportSize({ width: 375, height: 812 });
  await page.emulateMedia({ colorScheme: "dark", reducedMotion: "reduce" });
  const release = Promise.withResolvers<void>();
  await page.route("**/api/v1/oidc/applications", async (route) => {
    await release.promise;
    await route.fulfill({ json: { user_id: member.account.id, applications: [] } });
  });
  await page.goto("/account?section=applications");
  const panel = page.getByTestId("account-applications");
  const skeleton = panel.locator(".account-reveal__skeleton");
  const empty = page.getByTestId("oidc-applications-empty");
  try {
    await expect(skeleton).toBeVisible();
    await expect(page.getByTestId("oidc-refresh")).toBeDisabled();
    await expect(empty).toHaveCount(0);
    expect(await skeleton.evaluate((el) => el.getAnimations({ subtree: true }).length)).toBe(0);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
      true,
    );
  } finally {
    release.resolve();
  }
  await expect(empty).toBeVisible();
  await expect(skeleton).toHaveCount(0);
  await expect(page.getByTestId("oidc-refresh")).toBeEnabled();
});
