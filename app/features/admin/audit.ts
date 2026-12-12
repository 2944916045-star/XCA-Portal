import type { components } from "../../../backend/api/openapi.generated";
import type { MessageKey } from "../../i18n";
import { isUUID } from "../../utils/uuid";
import { validAdminReason } from "../authorization/reason";

export type AuditEvent = components["schemas"]["AuditEvent"];
export type AuditPage = components["schemas"]["AuditPage"];
export type AuditDomain = AuditEvent["domain"];

export const auditDomains = ["membership", "rbac"] as const satisfies readonly AuditDomain[];
export const operations = {
  membership: [
    "membership.created",
    "membership.status_changed",
    "department.assigned",
    "department.ended",
    "invitation.created",
    "invitation.used",
    "invitation.revoked",
  ],
  rbac: ["role.granted", "role.revoked", "role.bootstrap", "role.recover", "account.disabled"],
} as const satisfies Record<AuditDomain, readonly AuditEvent["operation"][]>;
export const targets = {
  membership: ["membership", "department_assignment", "invitation"],
  rbac: ["role_assignment", "account"],
} as const satisfies Record<AuditDomain, readonly AuditEvent["target_type"][]>;

export const idFields = ["actor_id", "target_user_id", "event_id", "correlation_id"] as const;
export const resourceFields = {
  membership: ["department_assignment_id", "invitation_id"],
  rbac: ["role_assignment_id"],
} as const satisfies Record<AuditDomain, readonly (keyof AuditEvent)[]>;
export const actorSources = [
  "web",
  "cli",
  "system",
] as const satisfies readonly AuditEvent["actor_source"][];
export const timeFields = ["from", "to"] as const;
export const blankFilters = {
  domain: "",
  operation: "",
  target_type: "",
  actor_source: "",
  invitation_id: "",
  from: "",
  to: "",
  actor_id: "",
  target_user_id: "",
  event_id: "",
  correlation_id: "",
  operator: "",
  department_assignment_id: "",
  role_assignment_id: "",
};
export type AuditFilters = typeof blankFilters;
type FilterError = Extract<MessageKey, `adminAudit.invalid${string}`>;
type SearchResult = { query: string; error?: never } | { query?: never; error: FilterError };

function resourceFilters(
  filters: AuditFilters,
  selected: readonly AuditDomain[],
  params: URLSearchParams,
): FilterError | undefined {
  for (const domain of auditDomains) {
    for (const key of resourceFields[domain]) {
      const id = filters[key].trim().toLowerCase();
      if (!id) continue;
      if (!selected.includes(domain)) return "adminAudit.invalidFilter";
      if (key !== "department_assignment_id" && !isUUID(id)) return "adminAudit.invalidId";
      if (
        key === "department_assignment_id" &&
        (!/^[1-9]\d{0,18}$/.test(id) || (id.length === 19 && id > "9223372036854775807"))
      ) {
        return "adminAudit.invalidDepartmentId";
      }
      params.set(key, id);
    }
  }
  if (filters.operator) {
    const operator = filters.operator;
    if (!validAdminReason(operator) || [...operator].length > 120 || /\p{Cc}/u.test(operator)) {
      return "adminAudit.invalidOperator";
    }
    params.set("operator", operator);
  }
  return undefined;
}

// Keep UUIDs and timestamps out of the navigation URL; submit only the applied filters to the API.
// 标识和时间筛选仅在应用筛选后发给接口，不写入页面地址。
export function auditSearch(filters: AuditFilters, allowed: readonly AuditDomain[]): SearchResult {
  const selected = allowed.filter((d) => !filters.domain || d === filters.domain);
  const params = new URLSearchParams();
  if (!selected.length) return { error: "adminAudit.invalidFilter" } as const;
  if (filters.domain) params.set("domain", filters.domain);
  if (filters.operation) {
    if (!selected.some((d) => operations[d].some((op) => op === filters.operation))) {
      return { error: "adminAudit.invalidFilter" } as const;
    }
    params.set("operation", filters.operation);
  }
  if (filters.target_type) {
    if (!selected.some((d) => targets[d].some((type) => type === filters.target_type))) {
      return { error: "adminAudit.invalidFilter" } as const;
    }
    params.set("target_type", filters.target_type);
  }
  if (filters.actor_source) {
    if (!actorSources.some((source) => source === filters.actor_source))
      return { error: "adminAudit.invalidFilter" };
    params.set("actor_source", filters.actor_source);
  }
  const error = resourceFilters(filters, selected, params);
  if (error) return { error } as const;
  for (const field of idFields) {
    const id = filters[field].trim().toLowerCase();
    if (!id) continue;
    if (!isUUID(id)) return { error: "adminAudit.invalidId" } as const;
    params.set(field, id);
  }
  if (!setTimeRange(params, filters)) return { error: "adminAudit.invalidTime" };
  return { query: params.toString() };
}

export function setTimeRange(
  params: URLSearchParams,
  filters: Pick<AuditFilters, "from" | "to">,
): boolean {
  let from: number | undefined;
  for (const field of timeFields) {
    if (!filters[field]) continue;
    const date = new Date(filters[field]);
    const time = date.getTime();
    if (!Number.isFinite(time)) return false;
    if (field === "from") from = time;
    else if (from !== undefined && (time < from || time - from > 90 * 86_400_000)) {
      return false;
    }
    params.set(field, date.toISOString());
  }
  return true;
}

export function auditDetailLink(id: string) {
  return { path: "/admin/audit", query: { id } };
}
