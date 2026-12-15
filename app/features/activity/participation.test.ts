import { expect, test } from "bun:test";
import { activityDraft, activityPayload } from "./editor";
import { checkInBlock, parsePulseQR, registrationAction } from "./participation";
import { activityErrorKey } from "./types";

const origin = "https://portal.xcac.net";
const token = "AbCdEfGhIjKlMnOpQrStUvWxYz0123456789-_AbCdE";
const qr = `${origin}/activities/workshop/checkin#pulse=${token}`;

test("only a Portal check-in QR can supply an activity and challenge", () => {
  expect(parsePulseQR(qr, origin)).toEqual({ slug: "workshop", token });
  for (const input of [
    "not a URL",
    qr.replace(origin, "https://another.example"),
    qr.replace("/checkin", "/pulse"),
    qr.replace("#pulse", "#display"),
    qr.replace("#pulse", "?pulse"),
    qr.replace(token, "%ZZ"),
    `${qr}&pulse=${token}`,
  ])
    expect(parsePulseQR(input, origin)).toBeUndefined();
});

test("switching format never publishes a hidden venue, URL or public link policy", () => {
  const form = {
    ...activityDraft(),
    title: "Workshop",
    slug: "workshop",
    location: "A201",
    online_url: "https://example.org/meet",
    online_access_policy: "public" as const,
  };
  expect(activityPayload(form)).toMatchObject({
    input: { location: "A201", online_url: null, online_access_policy: "registered" },
  });
  expect(activityPayload({ ...form, format: "online" })).toMatchObject({
    input: { location: "", online_url: form.online_url, online_access_policy: "public" },
  });
  expect(activityPayload({ ...form, format: "hybrid" })).toMatchObject({
    input: { location: "A201", online_url: form.online_url },
  });
  expect(activityPayload({ ...form, online_url: "not https" })).toHaveProperty("input");
  expect(activityPayload({ ...form, format: "online", online_url: "http://example.org" })).toEqual({
    error: "activity.editor.invalidUrl",
  });
  expect(activityPayload({ ...form, ends_at: form.starts_at })).toEqual({
    error: "activity.editor.invalidDates",
  });
  expect(activityPayload({ ...form, capacity: "3.5" })).toEqual({
    error: "activity.editor.invalidCapacity",
  });
});

const registration = {
  status: "published",
  registration_open: true,
  eligible_for_register: true,
  registration_opens_at: null,
  registration_closes_at: null,
  ends_at: "2030-01-01T00:00:00Z",
  my_registration_status: null,
  registered_count: 10,
  capacity: 10,
  waitlist_enabled: false,
} as const;

test("registration explains the blocking condition without disabling valid cancellation or waitlisting", () => {
  expect(registrationAction(registration, true)).toEqual({
    reason: "activity.error.activity_full",
  });
  expect(registrationAction({ ...registration, waitlist_enabled: true }, true)).toEqual({
    action: "waitlist",
  });
  expect(registrationAction({ ...registration, capacity: null }, false)).toEqual({
    action: "login",
  });
  expect(registrationAction({ ...registration, eligible_for_register: false }, true)).toEqual({
    reason: "activity.memberRequired",
  });
  expect(registrationAction({ ...registration, my_registration_status: "rejected" }, true)).toEqual(
    { reason: "activity.registrationRejected" },
  );
  const closed = {
    ...registration,
    registration_open: false,
    my_registration_status: "registered" as const,
  };
  expect(registrationAction(closed, true)).toEqual({ action: "cancel" });
  expect(registrationAction({ ...closed, status: "completed" }, true)).toEqual({
    reason: "activity.inactive.completed",
  });
  expect(registrationAction({ ...closed, status: "cancelled" }, false)).toEqual({
    reason: "activity.inactive.cancelled",
  });
  expect(
    registrationAction(
      { ...registration, registration_open: false, registration_opens_at: "2029-01-01T00:00:00Z" },
      true,
      0,
    ),
  ).toEqual({ reason: "activity.registrationEarly" });
  expect(activityErrorKey("activity_conflict", "create")).toBe("activity.conflict.create");
  expect(activityErrorKey("activity_conflict", "publish")).toBe("activity.conflict.publish");
});

const context = {
  activity_status: "published",
  session_status: "open",
  authenticated: true,
  already_checked_in: false,
  eligible: false,
  require_registration: true,
  my_registration_status: null,
} as const;

test("a paused or closed session blocks even an eligible participant; participation is not management", () => {
  expect(checkInBlock(context)).toBe("activity.pulse.registerFirst");
  expect(checkInBlock({ ...context, my_registration_status: "waitlisted" })).toBe(
    "activity.pulse.waitlisted",
  );
  expect(checkInBlock({ ...context, require_registration: false, eligible: true })).toBeUndefined();
  expect(checkInBlock({ ...context, eligible: true, session_status: "paused" })).toBe(
    "activity.projection.paused",
  );
  expect(checkInBlock({ ...context, eligible: true, session_status: "closed" })).toBe(
    "activity.pulse.closed",
  );
  expect(checkInBlock({ ...context, authenticated: false })).toBe("activity.pulse.signinRequired");
  expect(checkInBlock({ ...context, already_checked_in: true })).toBe(
    "activity.pulse.alreadyCheckedIn",
  );
});
