import { expect, test } from "bun:test";
import type { components } from "../../../backend/api/openapi.generated";
import en from "../../i18n/locales/en.json";
import zh from "../../i18n/locales/zh-CN.json";
import { parseRoleCatalog } from "../admin/role-records";
import { parsePermissions } from "./client";
import { roleBundles } from "./role-presets";

type Catalog = components["schemas"]["RBACCatalog"];
type CatalogMedia = { examples: { global: { value: Catalog } } };
type CatalogContract = {
  paths: {
    "/api/v1/rbac/roles": {
      get: { responses: { "200": { content: { "application/json": CatalogMedia } } } };
    };
  };
  components: {
    schemas: {
      RBACRole: { enum: string[] };
      RBACBundle: { enum: string[] };
      RBACPermission: { enum: string[] };
      RBACScope: { properties: { type: { const: string } }; additionalProperties: boolean };
    };
  };
};

test("the published PostgreSQL catalog is accepted by the portal and names every displayed role in both locales", async () => {
  const file = Bun.file(new URL("../../../backend/api/openapi.yaml", import.meta.url));
  const { paths, components } = Bun.YAML.parse(await file.text()) as CatalogContract;
  const { global } =
    paths["/api/v1/rbac/roles"].get.responses["200"].content["application/json"].examples;
  const { roles } = global.value;
  const { RBACPermission, RBACRole, RBACBundle, RBACScope } = components.schemas;
  expect(parseRoleCatalog(global.value)).toEqual(global.value);
  expect(RBACBundle.enum.toSorted()).toEqual(["full_admin", "operations_admin"]);
  expect(roleBundles.full_admin).toEqual(["access_admin", "activity_admin", "membership_admin"]);
  expect(roleBundles.operations_admin).toEqual(["activity_admin", "membership_admin"]);
  for (const messages of [zh, en]) {
    expect(messages["accountPermissions.full_admin"].trim()).not.toBe("");
    expect(messages["accountPermissions.operations_admin"].trim()).not.toBe("");
  }
  expect(RBACRole.enum.toSorted()).toEqual(roles.map((row) => row.role).sort());
  const union = new Set(roles.flatMap((row) => row.permissions));
  expect(RBACPermission.enum.toSorted()).toEqual([...union].sort());
  const full = {
    user_id: "11111111-1111-4111-8111-111111111111",
    roles: roles.map(({ role, scope }) => ({ role, scope })),
    permissions: [...union],
  };
  expect(parsePermissions(full)).toEqual(full);
  expect(RBACScope.additionalProperties).toBe(false);
  expect(RBACScope.properties.type.const).toBe("global");

  for (const { role, scope, permissions, requires_active_member, web_delegable } of roles) {
    expect(requires_active_member).toBe(true);
    expect(web_delegable).toBe(role !== "access_admin");
    const snapshot = { user_id: full.user_id, roles: [{ role, scope }], permissions };
    if (role === "access_admin") expect(parsePermissions(snapshot)).toBeUndefined();
    else expect(parsePermissions(snapshot)).toEqual(snapshot);
    const stale = roles.map((row) =>
      row.role === role ? { ...row, requires_active_member: false } : row,
    );
    expect(parseRoleCatalog({ roles: stale })).toBeUndefined();
    const invitationPermissions = [
      "invitation.read",
      "invitation.create",
      "invitation.revoke",
    ] as const;
    for (const permission of invitationPermissions) {
      expect(permissions.includes(permission)).toBe(role === "membership_admin");
    }
    const activityPermissions = [
      "activity.manage",
      "activity.publish",
      "activity.registration.manage",
      "activity.attendance.manage",
      "activity.audit.read",
    ] as const;
    for (const permission of activityPermissions) {
      expect(permissions.includes(permission)).toBe(role === "activity_admin");
    }
    const otherAudit = role === "access_admin" ? "audit.membership.read" : "audit.rbac.read";
    const wrongDomain = permissions.map((id) =>
      id.startsWith("audit.") || id === "activity.audit.read" ? otherAudit : id,
    );
    expect(parsePermissions({ ...snapshot, permissions: wrongDomain })).toBeUndefined();
    expect(
      parsePermissions({ ...snapshot, roles: [{ role, scope: { type: "department" } }] }),
    ).toBeUndefined();
    for (const messages of [zh, en]) {
      expect(messages[`accountPermissions.${role}`].trim()).not.toBe("");
      expect(messages[`accountPermissions.${role}Description`].trim()).not.toBe("");
      expect(messages[`accountPermissions.${scope.type}`].trim()).not.toBe("");
    }
  }
});
