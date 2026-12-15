import type { components } from "../../../backend/api/openapi.generated";
import { isUUID } from "../../utils/uuid";
import { record } from "../authorization/assignment-records";
import { isRole, matchesRolePermissions } from "../authorization/client";
import { isDelegableRole } from "../authorization/role-presets";

type Schema = components["schemas"];
export type RoleCatalog = Schema["RBACCatalog"];
export type Candidate = Schema["AssignmentCandidate"];
export type Assignment = Schema["RBACAssignment"];

function globalScope(value: unknown) {
  return record(value) && value.type === "global" && Object.keys(value).length === 1;
}

function catalogRole(value: unknown): value is Schema["RBACCatalogRole"] {
  return (
    record(value) &&
    isRole(value.role) &&
    globalScope(value.scope) &&
    value.web_delegable === isDelegableRole(value.role) &&
    value.requires_active_member === true &&
    matchesRolePermissions(value.role, value.permissions)
  );
}

export function parseRoleCatalog(raw: unknown): RoleCatalog | undefined {
  if (
    record(raw) &&
    Array.isArray(raw.roles) &&
    raw.roles.length === 3 &&
    raw.roles.every(catalogRole) &&
    new Set(raw.roles.map((entry) => entry.role)).size === raw.roles.length
  )
    return { roles: raw.roles };
}

function cursor(value: unknown): value is string | null {
  return value === null || isUUID(value);
}

function candidate(value: unknown): value is Candidate {
  return (
    record(value) &&
    isUUID(value.user_id) &&
    typeof value.display_name === "string" &&
    typeof value.login_name === "string"
  );
}

export function parseRoleCandidates(raw: unknown): Schema["CandidatePage"] | undefined {
  if (
    record(raw) &&
    cursor(raw.next_cursor) &&
    Array.isArray(raw.candidates) &&
    raw.candidates.every(candidate)
  ) {
    return { candidates: raw.candidates, next_cursor: raw.next_cursor };
  }
}

function nullableText(value: unknown) {
  return value === null || typeof value === "string";
}

function time(value: unknown) {
  return typeof value === "string" && Number.isFinite(Date.parse(value));
}

function assignment(value: unknown): value is Assignment {
  if (
    !record(value) ||
    !isUUID(value.id) ||
    !isUUID(value.user_id) ||
    !isRole(value.role) ||
    !globalScope(value.scope)
  )
    return false;
  return (
    typeof value.effective === "boolean" &&
    time(value.granted_at) &&
    cursor(value.granted_by) &&
    nullableText(value.grant_operator) &&
    typeof value.grant_reason === "string" &&
    (value.grant_source === "web" ||
      value.grant_source === "cli" ||
      value.grant_source === "cli_bootstrap" ||
      value.grant_source === "cli_recover") &&
    (value.revoked_at === null || time(value.revoked_at)) &&
    cursor(value.revoked_by) &&
    nullableText(value.revoke_operator) &&
    nullableText(value.revoke_reason) &&
    (value.revoke_source === null ||
      value.revoke_source === "web" ||
      value.revoke_source === "cli" ||
      value.revoke_source === "membership_lifecycle" ||
      value.revoke_source === "account_lifecycle")
  );
}

export function parseRoleAssignments(raw: unknown): Schema["RBACAssignmentPage"] | undefined {
  if (
    record(raw) &&
    cursor(raw.next_cursor) &&
    Array.isArray(raw.assignments) &&
    raw.assignments.every(assignment)
  ) {
    return { assignments: raw.assignments, next_cursor: raw.next_cursor };
  }
}
