import { ACCOUNT_ROUTE } from "~/config/site";

export const accountSections = [
  "overview",
  "profile",
  "organization",
  "activities",
  "security",
  "applications",
] as const;
export type AccountSection = (typeof accountSections)[number];

export function accountSection(value: unknown): AccountSection {
  return accountSections.find((section) => section === value) ?? "overview";
}

export function accountLink(section: AccountSection) {
  return section === "overview" ? ACCOUNT_ROUTE : `${ACCOUNT_ROUTE}?section=${section}`;
}
