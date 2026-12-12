import { expect, test } from "@playwright/test";
import { startAdmin } from "./admin-session";

test("@live-passkey role screen delegates with Passkeys and observes a lost revocation response", async ({
  page,
  context,
  request,
}) => {
  const session = await startAdmin(page, context, request, "access_admin");
  try {
    const verifications: string[] = [];
    page.on("request", (req) => {
      if (new URL(req.url()).pathname === "/api/v1/rbac/step-up/options") {
        verifications.push(req.postDataJSON().method);
      }
    });
    await page.goto("/admin/roles");
    const candidates = page.getByRole("region", { name: /可授予角色的成员|Eligible members/ });
    const history = page.getByRole("region", { name: /角色分配记录|Role assignments/ });
    await candidates.getByRole("searchbox").fill(session.login);
    await candidates.getByRole("button", { name: /^(搜索|Search)$/ }).click();
    const grant = candidates
      .getByRole("row")
      .filter({ hasText: session.target })
      .getByRole("button", { name: /授予角色|Grant role/ });
    await grant.click();
    const dialog = page.getByRole("dialog");
    await expect(dialog).toContainText(session.target);
    await dialog.getByRole("textbox").fill("discarded grant reason");
    await dialog.getByRole("button", { name: /^(取消|Cancel)$/ }).click();
    await expect(dialog).not.toBeVisible();
    await grant.click();
    const reason = dialog.getByRole("textbox");
    await expect(reason).toHaveValue("");
    await reason.fill("temporary membership management duty");
    const granted = page.waitForResponse(
      (r) =>
        new URL(r.url()).pathname === "/api/v1/rbac/assignments" && r.request().method() === "POST",
    );
    await dialog.getByRole("button", { name: /确认授予|Confirm grant/ }).click();
    const response = await granted;
    expect(response.status()).toBe(201);
    const assignment = (await response.json()).id as string;
    const row = history.getByRole("row").filter({ hasText: assignment });
    await expect(row).toContainText("temporary membership management duty");
    await expect(row).toContainText(session.actor);
    await expect(row.getByText(/^(当前有效|Effective)$/)).toBeVisible();
    await candidates.getByRole("searchbox").fill(session.login);
    await candidates.getByRole("button", { name: /^(搜索|Search)$/ }).click();
    await expect(
      candidates.getByText(/没有符合条件的候选人|No eligible members match/),
    ).toBeVisible();
    let writes = 0;
    await page.route(`**/api/v1/rbac/assignments/${assignment}`, async (route) => {
      writes++;
      const committed = await route.fetch();
      expect(committed.status()).toBe(200);
      await route.abort("failed");
    });
    await row.getByRole("button", { name: /撤销角色|Revoke role/ }).click();
    await expect(dialog).toContainText(assignment);
    await reason.fill("membership management duty ended");
    await dialog.getByRole("button", { name: /确认撤销|Confirm revocation/ }).click();
    await expect(
      page.getByRole("status").filter({
        hasText: /只读核对发现该分配已撤销|read-only check found the assignment revoked/,
      }),
    ).toBeVisible();
    await expect(row).toContainText("membership management duty ended");
    await expect(row.getByText(/^(当前无效|Not effective)$/)).toBeVisible();
    await expect(row.getByRole("button", { name: /撤销角色|Revoke role/ })).toHaveCount(0);
    await history
      .getByRole("checkbox", { name: /仅显示未撤销分配|Only unrevoked assignments/ })
      .press("Space");
    await expect(history.getByText(/第 1 页|Page 1/, { exact: true })).toBeVisible();
    await expect(row).toHaveCount(0);
    expect(writes).toBe(1);
    expect(verifications).toEqual(["passkey", "passkey"]);
  } finally {
    session.finish();
  }
});
