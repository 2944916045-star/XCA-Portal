import { expect, test } from "bun:test";
import type { components } from "../../../backend/api/openapi.generated";
import rolesEn from "../../i18n/admin/roles.en.json";
import rolesZh from "../../i18n/admin/roles.zh-CN.json";
import en from "../../i18n/locales/en.json";
import zh from "../../i18n/locales/zh-CN.json";
import { parsePermissions } from "./client";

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
  const { RBACPermission, RBACRole, RBACScope } = components.schemas;
  expect(RBACRole.enum.toSorted()).toEqual(roles.map((row) => row.role).sort());
  const union = new Set(roles.flatMap((row) => row.permissions));
  expect(RBACPermission.enum.toSorted()).toEqual([...union].sort());
  for (const permission of union) {
    for (const messages of [rolesZh, rolesEn]) {
      expect(messages[`adminRoles.permission.${permission}`].trim()).not.toBe("");
    }
  }
  expect(RBACScope.additionalProperties).toBe(false);
  expect(RBACScope.properties.type.const).toBe("global");

  for (const { role, scope, permissions } of roles) {
    const snapshot = {
      user_id: "11111111-1111-4111-8111-111111111111",
      roles: [{ role, scope }],
      permissions,
    };
    expect(parsePermissions(snapshot)).toEqual(snapshot);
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
    const otherAudit =
      role === "access_admin"
        ? "audit.membership.read"
        : role === "membership_admin"
          ? "audit.rbac.read"
          : "audit.rbac.read";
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
