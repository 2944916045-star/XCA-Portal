import { isUUID } from "../../utils/uuid";
import { setTimeRange } from "./audit";
import { invitationStatuses } from "./invitation-records";

export interface InvitationFilters {
  status: string;
  creator: string;
  from: string;
  to: string;
  limit: number;
}
export interface InvitationSelection {
  filters: InvitationFilters;
  params: string;
  cursors: string[];
}
export const pageSizes = [10, 25, 50].map((value) => ({ value, label: String(value) }));
export function initialSelection(): InvitationSelection {
  return {
    filters: { status: "", creator: "", from: "", to: "", limit: 25 },
    params: "limit=25",
    cursors: [],
  };
}

export function invitationSearch(filters: InvitationFilters) {
  const creator = filters.creator.trim().toLowerCase();
  if (creator && !isUUID(creator)) return { error: "adminAudit.invalidId" } as const;
  if (
    !pageSizes.some(({ value }) => value === filters.limit) ||
    (filters.status && !invitationStatuses.some((s) => s === filters.status))
  )
    return { error: "adminAudit.invalidFilter" } as const;
  const params = new URLSearchParams({ limit: String(filters.limit) });
  if (filters.status) params.set("status", filters.status);
  if (creator) params.set("creator_id", creator);
  if (!setTimeRange(params, filters)) return { error: "adminAudit.invalidTime" } as const;
  return { query: params.toString() } as const;
}
