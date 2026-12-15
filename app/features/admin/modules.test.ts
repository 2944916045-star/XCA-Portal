import { expect, test } from "bun:test";
import type { Permission } from "../authorization/client";
import { adminModules, allowsModule, moduleAt } from "./modules";

const members: Permission[] = [
  "membership.read",
  "membership.status.manage",
  "department.assignment.manage",
  "invitation.read",
  "invitation.create",
  "invitation.revoke",
  "audit.membership.read",
];
const access: Permission[] = [
  "rbac.catalog.read",
  "rbac.assignment.read",
  "rbac.assignment.grant",
  "rbac.assignment.revoke",
  "audit.rbac.read",
];

const activityGrants: Permission[] = [
  "activity.manage",
  "activity.publish",
  "activity.registration.manage",
  "activity.attendance.manage",
  "activity.audit.read",
];

test("navigation and member deep links follow the current effective grants, not previous access", () => {
  let grants: readonly Permission[] = members;
  const can = (p: Permission) => grants.includes(p);
  const visible = () =>
    adminModules.filter(({ path }) => allowsModule(moduleAt(path), can)).map(({ name }) => name);
  const member = moduleAt("/admin/members/e4b45068-a587-416e-aa3d-51bf987d6761");
  expect(visible()).toEqual(["overview", "members", "invitations", "audit"]);
  expect(allowsModule(member, can)).toBe(true);
  grants = [...members, ...activityGrants];
  expect(visible()).toEqual(["overview", "members", "invitations", "activities", "audit"]);
  expect(allowsModule(member, can)).toBe(true);
  grants = activityGrants;
  expect(visible()).toEqual(["activities"]);
  expect(allowsModule(member, can)).toBe(false);
  grants = [...members, ...access, ...activityGrants];
  expect(visible()).toEqual(["overview", "members", "invitations", "activities", "roles", "audit"]);
  grants = [];
  expect(visible()).toEqual([]);
});
