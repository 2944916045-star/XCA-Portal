import { expect, test } from "bun:test";
import { auditSearch, blankFilters } from "./audit";

const uuid = "fedcba98-7654-3210-abcd-0123456789ab";

test("invitation history requires membership audit access and a valid source and ID", () => {
  const filters = {
    ...blankFilters,
    invitation_id: ` ${uuid.toUpperCase()} `,
    actor_source: "web",
  };
  const params = new URLSearchParams(auditSearch(filters, ["membership"]).query);
  expect(params.get("invitation_id")).toBe(uuid);
  expect(params.get("actor_source")).toBe("web");
  expect(params.has("target_user_id")).toBe(false);
  expect(auditSearch(filters, ["rbac"]).error).toBe("adminAudit.invalidFilter");
  expect(auditSearch({ ...filters, invitation_id: "bad" }, ["membership"]).error).toBe(
    "adminAudit.invalidId",
  );
  expect(auditSearch({ ...filters, actor_source: "other" }, ["membership"]).error).toBe(
    "adminAudit.invalidFilter",
  );
  for (const operation of ["invitation.created", "invitation.used", "invitation.revoked"]) {
    const event = { ...blankFilters, operation, target_type: "invitation" };
    expect(new URLSearchParams(auditSearch(event, ["membership"]).query).get("operation")).toBe(
      operation,
    );
    expect(auditSearch(event, ["rbac"]).error).toBe("adminAudit.invalidFilter");
  }
});

test("resource filters keep exact identifiers and reject identifiers from unreadable domains", () => {
  const filters = { ...blankFilters, department_assignment_id: "9223372036854775807" };
  expect(auditSearch(filters, ["membership"]).query).toBe(
    "department_assignment_id=9223372036854775807",
  );
  expect(auditSearch(filters, ["rbac"]).error).toBe("adminAudit.invalidFilter");
  expect(
    auditSearch({ ...filters, department_assignment_id: "9223372036854775808" }, ["membership"])
      .error,
  ).toBe("adminAudit.invalidDepartmentId");
  const role = { ...blankFilters, role_assignment_id: uuid, target_user_id: uuid };
  const params = new URLSearchParams(auditSearch(role, ["rbac"]).query);
  expect(params.get("role_assignment_id")).toBe(uuid);
  expect(params.get("target_user_id")).toBe(uuid);
  expect(auditSearch({ ...role, domain: "membership" }, ["membership", "rbac"]).error).toBe(
    "adminAudit.invalidFilter",
  );
});

test("CLI operator filters count code points and encode literal query delimiters", () => {
  const operator = `${"𠮷".repeat(115)} +&= `;
  const result = auditSearch({ ...blankFilters, operator }, ["membership"]);
  expect(new URLSearchParams(result.query).get("operator")).toBe(operator);
  for (const invalid of [
    `${operator}x`,
    "operator\nname",
    "   ",
    "admin@example.invalid",
    "otp=654321",
  ]) {
    expect(auditSearch({ ...blankFilters, operator: invalid }, ["rbac"]).error).toBe(
      "adminAudit.invalidOperator",
    );
  }
});

test("audit ranges allow an open end and keep the server's inclusive 90-day boundary", () => {
  const filters = { ...blankFilters, from: "2026-01-01T08:00:00+08:00" };
  const open = new URLSearchParams(auditSearch(filters, ["membership"]).query);
  expect(open.get("from")).toBe("2026-01-01T00:00:00.000Z");
  expect(open.has("to")).toBe(false);
  const closed = { ...filters, to: "2026-04-01T00:00:00.000Z" };
  expect(new URLSearchParams(auditSearch(closed, ["membership"]).query).get("to")).toBe(closed.to);
  for (const to of ["2026-04-01T00:00:00.001Z", "2025-12-31T23:59:59.999Z"]) {
    expect(auditSearch({ ...filters, to }, ["membership"]).error).toBe("adminAudit.invalidTime");
  }
});
