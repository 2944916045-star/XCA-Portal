import { randomUUID } from "node:crypto";
import { type BrowserContext, expect, type Page, test } from "@playwright/test";
import type { components } from "../../../backend/api/openapi.generated";
import { startAdmin } from "./admin-session";
import { dbExec } from "./support";

type Event = components["schemas"]["AuditEvent"];
type EventPage = components["schemas"]["AuditPage"];

async function openOverviewEvent(page: Page, context: BrowserContext, membership: boolean) {
  const domain = membership ? "membership" : "rbac";
  const response = await context.request.get("/api/v1/admin/overview");
  expect(response.status()).toBe(200);
  const overview: components["schemas"]["AdminOverview"] = await response.json();
  expect(overview[membership ? "rbac" : "membership"]).toBeNull();
  const event = overview[domain]?.recent[0];
  if (!event) throw new Error(`Expected a visible ${domain} audit event from the fixture`);

  await page.goto("/admin");
  const heading = (name: string) => page.getByRole("heading", { name, exact: true });
  await expect(
    heading(membership ? "Membership overview" : "Role assignment overview"),
  ).toBeVisible();
  await expect(
    heading(membership ? "Role assignment overview" : "Membership overview"),
  ).toHaveCount(0);
  const metric = membership ? "No membership" : "Currently effective";
  const count = membership ? overview.membership?.statuses.none : overview.rbac?.effective;
  await expect(page.getByText(metric, { exact: true }).locator("+ dd")).toHaveText(String(count));
  const [detail] = await Promise.all([
    page.waitForResponse((r) => new URL(r.url()).pathname === `/api/v1/admin/audit/${event.id}`),
    page.locator(`a[href="/admin/audit?id=${event.id}"]`).click(),
  ]);
  expect(detail.status()).toBe(200);
  const fresh: Event = await detail.json();
  expect(fresh.domain).toBe(domain);
  await expect(heading("Audit event details")).toBeVisible();
  await expect(page.getByText("Event ID", { exact: true }).locator("+ dd")).toHaveText(fresh.id);
  await expect(page.getByText("Reason for change", { exact: true }).locator("+ dd")).toHaveText(
    fresh.reason ?? "Unknown or not recorded",
  );
  return fresh;
}

async function checkGroupAndFilters(page: Page, event: Event) {
  const membership = event.domain === "membership";
  const [group] = await Promise.all([
    page.waitForResponse(
      (r) => new URL(r.url()).searchParams.get("correlation_id") === event.correlation_id,
    ),
    page.getByRole("button", { name: "View visible events in this group" }).click(),
  ]);
  expect(group.status()).toBe(200);
  const sameGroup: EventPage = await group.json();
  await expect(page.getByLabel("Correlation ID", { exact: true })).toHaveValue(
    event.correlation_id,
  );
  const records = page.getByRole("table", { name: "Audit records" });
  await expect(records.locator(`a[href="/admin/audit?id=${event.id}"]`)).toBeVisible();
  await expect(records.getByRole("link")).toHaveCount(sameGroup.events.length);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(
    true,
  );
  await test.info().attach(`${event.domain}-audit-narrow`, {
    body: await records.screenshot({ animations: "disabled" }),
    contentType: "image/png",
  });
  for (const [field, allowed, forbidden] of [
    [
      "Domain",
      membership ? "Membership" : "Access management",
      membership ? "Access management" : "Membership",
    ],
    [
      "Operation",
      membership ? "Membership created" : "Role granted",
      membership ? "Role granted" : "Membership created",
    ],
  ] as const) {
    await page.getByRole("combobox", { name: field, exact: true }).press("ArrowDown");
    await expect(page.getByRole("option", { name: allowed, exact: true })).toBeVisible();
    await expect(page.getByRole("option", { name: forbidden, exact: true })).toHaveCount(0);
    if (field === "Operation") {
      const invitation = page.getByRole("option", { name: "Invitation created", exact: true });
      if (membership) await expect(invitation).toBeVisible();
      else await expect(invitation).toHaveCount(0);
    }
    await page.keyboard.press("Escape");
    await expect(page.getByRole("combobox", { name: field, exact: true })).toHaveAttribute(
      "aria-expanded",
      "false",
    );
  }
  await expect(
    page.getByLabel(membership ? "Department assignment ID" : "Role assignment ID", {
      exact: true,
    }),
  ).toBeVisible();
  await expect(
    page.getByLabel(membership ? "Role assignment ID" : "Department assignment ID", {
      exact: true,
    }),
  ).toHaveCount(0);
}

async function checkExactMatch(page: Page, event: Event) {
  await page.getByRole("combobox", { name: "Domain", exact: true }).click();
  await page
    .getByRole("option", {
      name: event.domain === "membership" ? "Membership" : "Access management",
      exact: true,
    })
    .click();
  await page.getByRole("combobox", { name: "Actor source", exact: true }).click();
  const source = { cli: "CLI", web: "Web", system: "System" }[event.actor_source];
  await page.getByRole("option", { name: source, exact: true }).click();
  await page.getByLabel("Correlation ID", { exact: true }).fill("");
  await page.getByLabel("Event ID", { exact: true }).fill(event.id);
  if (event.operator) await page.getByLabel("CLI operator", { exact: true }).fill(event.operator);
  if (event.role_assignment_id)
    await page.getByLabel("Role assignment ID", { exact: true }).fill(event.role_assignment_id);
  const [exact] = await Promise.all([
    page.waitForResponse((r) => new URL(r.url()).searchParams.get("event_id") === event.id),
    page.getByRole("button", { name: "Apply filters" }).click(),
  ]);
  expect(exact.status()).toBe(200);
  const filters = new URL(exact.url()).searchParams;
  expect(filters.get("domain")).toBe(event.domain);
  expect(filters.get("actor_source")).toBe(event.actor_source);
  expect(filters.get("operator")).toBe(event.operator);
  expect(filters.get("role_assignment_id")).toBe(event.role_assignment_id);
  const result: EventPage = await exact.json();
  expect(result.events.map((e) => e.id)).toEqual([event.id]);
  const links = page.getByRole("table", { name: "Audit records" }).getByRole("link");
  await expect(links).toHaveCount(1);
  await expect(links).toHaveAttribute("href", `/admin/audit?id=${event.id}`);
  const target = event.target_user_id ?? event.invitation_id;
  if (!target) throw new Error("Audit event has no target");
  await page
    .getByLabel(event.target_user_id ? "Target account ID" : "Invitation ID", { exact: true })
    .fill(target);
  await page.getByLabel("Event ID", { exact: true }).fill(target);
  await page.getByRole("button", { name: "Apply filters" }).click();
  await expect(page.getByText("No visible records match.")).toBeVisible();
  await expect(links).toHaveCount(0);
}

async function checkInvitationHistory(page: Page) {
  const id = randomUUID();
  const login = `invite-${id.slice(0, 8)}`;
  dbExec(`INSERT INTO invitations(id,token_digest,email,login_name,display_name,expires_at)
    VALUES('${id}',sha256('${id}'::bytea),'${login}@example.invalid','${login}','Audit',now()+interval '1 day');
    UPDATE invitations SET revoked_at=clock_timestamp(),active_slot=false WHERE id='${id}'`);
  await page.getByRole("button", { name: "Clear filters" }).click();
  await page.getByLabel("Invitation ID", { exact: true }).fill(id);
  await page.getByRole("combobox", { name: "Target type", exact: true }).click();
  await page.getByRole("option", { name: "Invitation", exact: true }).click();
  await page.getByRole("combobox", { name: "Actor source", exact: true }).click();
  await page.getByRole("option", { name: "System", exact: true }).click();
  const [response] = await Promise.all([
    page.waitForResponse((r) => new URL(r.url()).searchParams.get("invitation_id") === id),
    page.getByRole("button", { name: "Apply filters" }).click(),
  ]);
  expect(response.status()).toBe(200);
  const params = new URL(response.url()).searchParams;
  expect(params.get("target_type")).toBe("invitation");
  expect(params.get("actor_source")).toBe("system");
  const result: EventPage = await response.json();
  expect(result.events.map((event) => event.operation)).toEqual([
    "invitation.revoked",
    "invitation.created",
  ]);
  for (const event of result.events) {
    expect(event.invitation_id).toBe(id);
    expect(event.target_user_id).toBeNull();
    expect(event.actor_source).toBe("system");
  }
  const records = page.getByRole("table", { name: "Audit records" });
  await expect(records.getByText(id, { exact: true })).toHaveCount(2);
  await records.getByRole("link", { name: "Invitation revoked" }).click();
  for (const [label, text] of [
    ["Invitation ID", id],
    ["Previous state", "Active"],
    ["New state", "Revoked"],
  ] as const) {
    await expect(page.getByText(label, { exact: true }).locator("+ dd")).toHaveText(text);
  }
  await expect(page.getByText("Target account ID", { exact: true })).toHaveCount(0);
  await expect(page.getByRole("link", { name: "View invitation", exact: true })).toHaveAttribute(
    "href",
    `/admin/invitations?id=${id}`,
  );
  await page.getByRole("link", { name: "View invitation history" }).click();
  await expect(page.getByLabel("Invitation ID", { exact: true })).toHaveValue(id);
  await expect(records.getByRole("link")).toHaveCount(2);
  await expect(records.getByRole("link", { name: "Invitation created" })).toBeVisible();
}

for (const role of ["membership_admin", "access_admin"] as const) {
  test(`@live-passkey ${role} follows a visible overview event and filters the narrow audit list`, async ({
    page,
    context,
    request,
  }) => {
    const session = await startAdmin(page, context, request, role);
    try {
      await context.addCookies([
        { name: "xca-locale", value: "en", url: new URL(page.url()).origin },
      ]);
      await page.emulateMedia({ reducedMotion: "reduce" });
      await page.setViewportSize({ width: 375, height: 812 });
      const event = await openOverviewEvent(page, context, role === "membership_admin");
      await checkGroupAndFilters(page, event);
      await checkExactMatch(page, event);
      if (role === "membership_admin") await checkInvitationHistory(page);
      else await expect(page.getByLabel("Invitation ID", { exact: true })).toHaveCount(0);
    } finally {
      session.finish();
    }
  });
}
