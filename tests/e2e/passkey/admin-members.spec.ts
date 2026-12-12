import { expect, type Page, test } from "@playwright/test";
import { startAdmin } from "./admin-session";
import { dbExec } from "./support";

async function browseDirectory(page: Page, login: string) {
  const prefix = `pages-${login.slice(-8)}`;
  dbExec(`INSERT INTO users (email, login_name, display_name)
    SELECT '${prefix}-'||n||'@example.invalid', '${prefix}-'||n, 'Directory example '||n
    FROM generate_series(1, 11) n`);
  const search = page.getByLabel("Search accounts");
  await search.fill(prefix);
  await page.getByRole("combobox", { name: "Rows per page" }).click();
  await page.getByRole("option", { name: "10", exact: true }).click();
  await page.getByRole("button", { name: "Apply filters" }).click();
  const links = page.getByRole("table", { name: "Directory results" }).getByRole("link");
  await expect(links).toHaveCount(10);
  const first = await links.allTextContents();
  const next = page.getByRole("button", { name: "Next page" });
  const [continuation] = await Promise.all([
    page.waitForResponse((r) => new URL(r.url()).searchParams.has("cursor")),
    next.press("Enter"),
  ]);
  const params = new URL(continuation.url()).searchParams;
  expect(params.get("limit")).toBe("10");
  expect(params.get("q")).toBe(prefix);
  await expect(links).toHaveCount(1);
  expect(new Set([...first, ...(await links.allTextContents())]).size).toBe(11);
  await expect(next).toBeDisabled();
  await page.getByRole("button", { name: "Previous page" }).click();
  await expect(links).toHaveText(first);
}

async function reviewStatus(page: Page, status: string, reason: string) {
  await page.getByRole("button", { name: "Change membership status" }).click();
  await page.getByRole("radio", { name: status, exact: true }).press("Space");
  await page.getByLabel("Reason for change").fill(reason);
  await page.getByRole("button", { name: "Review change" }).click();
  await expect(page.getByTestId("member-review")).toContainText(reason);
}

async function admitFromDirectory(page: Page, login: string, target: string) {
  await page.goto("/admin/members");
  await browseDirectory(page, login);
  await page.getByLabel("Search accounts").fill(login);
  await page.getByRole("combobox", { name: "Membership status" }).click();
  await page.getByRole("option", { name: "No membership record" }).click();
  const search = page.waitForResponse((res) => {
    const url = new URL(res.url());
    return url.searchParams.get("q") === login && url.searchParams.get("status") === "none";
  });
  await page.getByRole("button", { name: "Apply filters" }).click();
  expect((await search).status()).toBe(200);
  const results = page.getByRole("table", { name: "Directory results" });
  await expect(results).toContainText("No membership record");
  await results.getByRole("link", { name: login, exact: true }).click();
  await expect(page.getByTestId("member-summary")).toContainText(target);
  await expect(page.getByRole("button", { name: "Change department assignments" })).toHaveCount(0);
  await expect(page.getByText(/latest 50 entries/)).toBeVisible();

  await reviewStatus(page, "Pending", "Open a membership record");
  const verified = page.waitForResponse(
    (res) => new URL(res.url()).pathname === `/api/v1/admin/members/${target}/step-up/verify`,
  );
  await page.getByRole("button", { name: "Confirm with Passkey" }).click();
  expect((await verified).status()).toBe(204);
  await expect(page.getByTestId("member-current-status")).toHaveText("Pending");
  await reviewStatus(page, "Active member", "Approve membership");
  await page.getByRole("button", { name: "Confirm with recent OTP" }).click();
  await expect(page.getByTestId("member-current-status")).toHaveText("Active member");
}

test("@live-passkey member directory confirms bound status and department changes without replay", async ({
  page,
  context,
  request,
}) => {
  const { actor, target, login, finish } = await startAdmin(
    page,
    context,
    request,
    "membership_admin",
  );
  try {
    const origin = new URL(page.url()).origin;
    const path = `/api/v1/admin/members/${target}`;
    await context.addCookies([{ name: "xca-locale", value: "en", url: origin }]);
    await admitFromDirectory(page, login, target);

    const editDepartments = page.getByRole("button", { name: "Change department assignments" });
    await editDepartments.click();
    await page.getByRole("checkbox", { name: "AI", exact: true }).press("Space");
    await page.getByRole("checkbox", { name: "Hardware" }).press("Space");
    await page.getByLabel("Reason for change").fill("Initial department assignments");
    await page.getByRole("button", { name: "Review change" }).click();
    await expect(page.getByTestId("member-review")).toContainText("No department assignments");
    await expect(page.getByTestId("member-review")).toContainText("AI, Hardware");
    await page.getByRole("button", { name: "Confirm department replacement" }).click();
    await expect(page.getByTestId("member-current-departments")).toHaveText("AI, Hardware");

    await editDepartments.click();
    await page.getByRole("checkbox", { name: "Events" }).press("Space");
    await page.getByLabel("Reason for change").fill("Review an additional department");
    await page.getByRole("button", { name: "Review change" }).click();
    const detail = await context.request.get(path);
    expect(detail.status()).toBe(200);
    const concurrent = await context.request.put(`${path}/departments`, {
      headers: { Origin: origin, "X-XCA-Expected-User": actor },
      data: {
        version: (await detail.json()).version,
        departments: ["ai"],
        reason: "Concurrent department decision",
      },
    });
    expect(concurrent.status()).toBe(204);
    const stale = page.waitForResponse(
      (res) => new URL(res.url()).pathname === `${path}/departments`,
    );
    await page.getByRole("button", { name: "Confirm department replacement" }).click();
    expect((await stale).status()).toBe(409);
    await expect(page.getByText(/Review the latest record before deciding again/)).toBeVisible();
    await expect(page.getByTestId("member-current-departments")).toHaveText("AI");
    await expect(page.getByTestId("member-review")).toHaveCount(0);

    await reviewStatus(page, "Suspended", "Pause membership");
    let writes = 0;
    await page.route(`**${path}/status`, async (route) => {
      writes++;
      expect((await route.fetch()).status()).toBe(204);
      await route.abort("failed");
    });
    await page.getByRole("button", { name: "Confirm with Passkey" }).click();
    await expect(page.getByText(/The write result is unknown/)).toBeVisible();
    await expect(page.getByTestId("member-current-status")).toHaveText("Suspended");
    await expect(page.getByRole("table", { name: "Membership status history" })).toContainText(
      "Suspended",
    );
    expect(writes).toBe(1);
    await editDepartments.click();
    await expect(page.getByRole("checkbox", { name: "AI", exact: true })).toBeChecked();
    await expect(page.getByRole("checkbox", { name: "Hardware" })).toHaveCount(0);
    await page.goto(`/admin/members/${actor}`);
    await expect(page.getByText(/cannot change your own membership/)).toBeVisible();
    await expect(page.getByRole("button", { name: "Change membership status" })).toHaveCount(0);
  } finally {
    finish();
  }
});
