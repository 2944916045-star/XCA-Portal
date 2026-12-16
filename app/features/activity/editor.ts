import type { MessageKey } from "~/i18n";
import { type ActivityDetail, type ActivityInput, MAX_ACTIVITY_CATEGORIES } from "./types";

function localTime(date: Date) {
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

export type ActivityDraft = Pick<
  ActivityDetail,
  | "slug"
  | "title"
  | "summary"
  | "categories"
  | "organizer_label"
  | "featured"
  | "starts_at"
  | "ends_at"
  | "format"
  | "location"
  | "online_access_policy"
  | "visibility"
  | "eligibility"
  | "waitlist_enabled"
  | "description_md"
  | "recap_md"
> & { capacity: string; online_url: string };

export function activityDraft(edit?: ActivityDetail): ActivityDraft {
  const start = edit ? new Date(edit.starts_at) : new Date(Date.now() + 24 * 3600_000);
  return {
    slug: edit?.slug ?? "",
    title: edit?.title ?? "",
    summary: edit?.summary ?? "",
    categories: edit?.categories.slice() ?? ["tech_talk"],
    organizer_label: edit?.organizer_label ?? "",
    featured: edit?.featured ?? false,
    starts_at: localTime(start),
    ends_at: localTime(edit ? new Date(edit.ends_at) : new Date(start.getTime() + 2 * 3600_000)),
    format: edit?.format ?? "offline",
    location: edit?.format === "online" ? "" : (edit?.location ?? ""),
    online_url: edit?.format === "offline" ? "" : (edit?.online_url ?? ""),
    online_access_policy:
      edit?.format === "offline" ? "registered" : (edit?.online_access_policy ?? "registered"),
    visibility: edit?.visibility ?? "public",
    eligibility: edit?.eligibility ?? "active_member",
    capacity: edit?.capacity ? String(edit.capacity) : "",
    waitlist_enabled: edit?.waitlist_enabled ?? false,
    description_md: edit?.description_md ?? "",
    recap_md: edit?.recap_md ?? "",
  };
}

function validMeetingLink(value: string) {
  if (!/^https:\/\/[^\s/]+/i.test(value) || /\s/.test(value) || !URL.canParse(value)) return false;
  const url = new URL(value);
  return !url.username && !url.password && new TextEncoder().encode(value).length <= 500;
}

export function activityPayload(
  form: ActivityDraft,
  edit?: ActivityDetail,
): { input: ActivityInput } | { error: MessageKey } {
  const slug = form.slug.trim().toLowerCase();
  if (slug.length < 3 || slug.length > 80 || !/^[a-z0-9]+(?:-[a-z0-9]+)*$/.test(slug)) {
    return { error: "activity.editor.invalidSlug" };
  }
  const title = form.title.trim();
  if (!title) return { error: "activity.editor.missingTitle" };
  const { categories } = form;
  if (
    !categories.length ||
    categories.length > MAX_ACTIVITY_CATEGORIES ||
    new Set(categories).size !== categories.length
  ) {
    return { error: "activity.category.selection" };
  }
  const start = new Date(form.starts_at);
  const end = new Date(form.ends_at);
  if (!(end > start) || localTime(start) !== form.starts_at || localTime(end) !== form.ends_at) {
    return { error: "activity.editor.invalidDates" };
  }
  const capacity = form.capacity.trim() ? Number(form.capacity) : null;
  if (capacity !== null) {
    if (!Number.isInteger(capacity) || capacity < 1 || capacity > 10000) {
      return { error: "activity.editor.invalidCapacity" };
    }
    if (edit && capacity < edit.registered_count)
      return { error: "activity.editor.belowRegistered" };
  }
  const offline = form.format === "offline";
  const onlineURL = offline ? null : form.online_url.trim() || null;
  if (onlineURL && !validMeetingLink(onlineURL)) return { error: "activity.editor.invalidUrl" };
  return {
    input: {
      ...form,
      slug,
      title,
      summary: form.summary.trim(),
      organizer_label: form.organizer_label.trim(),
      starts_at: start.toISOString(),
      ends_at: end.toISOString(),
      capacity,
      location: form.format === "online" ? "" : form.location.trim(),
      online_url: onlineURL,
      online_access_policy: offline ? "registered" : form.online_access_policy,
      cover_url: edit?.cover_url,
      department_slug: edit?.department_slug,
      registration_opens_at: edit?.registration_opens_at,
      registration_closes_at: edit?.registration_closes_at,
      speakers: edit?.speakers ?? [],
      agenda: edit?.agenda ?? [],
      resources: edit?.resources ?? [],
    },
  };
}
