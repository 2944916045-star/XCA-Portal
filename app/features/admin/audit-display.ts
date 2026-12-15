import { computed } from "vue";
import { useSiteLocale } from "~/composables/useSiteLocale";
import { type AuditEvent, operations, targets } from "./audit";

export function useAuditDisplay() {
  const { t, locale } = useSiteLocale();
  const format = computed(
    () => new Intl.DateTimeFormat(locale.value, { dateStyle: "medium", timeStyle: "medium" }),
  );
  const unknown = () => t("adminAudit.unknown");
  function operation(event: AuditEvent) {
    return operations[event.domain].some((value) => value === event.operation)
      ? t(`adminAudit.operation.${event.operation}`)
      : unknown();
  }
  function target(event: AuditEvent) {
    return targets[event.domain].some((value) => value === event.target_type)
      ? t(`adminAudit.target.${event.target_type}`)
      : unknown();
  }
  function source(value: AuditEvent["actor_source"]) {
    return value === "web" || value === "cli" || value === "system"
      ? t(`adminAudit.source.${value}`)
      : unknown();
  }
  function time(value: string) {
    const stamp = Date.parse(value);
    return Number.isFinite(stamp) ? format.value.format(stamp) : unknown();
  }
  function status(value: AuditEvent["after_state"] | null, type: AuditEvent["target_type"]) {
    if (type === "invitation" && value === "active") return t("adminAudit.state.active");
    if (type === "account" && (value === "active" || value === "disabled"))
      return t(`adminMembers.account.${value}`);
    switch (value) {
      case "used":
      case "assigned":
      case "ended":
      case "granted":
      case "revoked":
        return t(`adminAudit.state.${value}`);
      case "pending":
      case "active":
      case "suspended":
      case "left":
        return t(`accountCenter.${value}`);
      default:
        return unknown();
    }
  }
  return { t, unknown, operation, target, source, time, status };
}
