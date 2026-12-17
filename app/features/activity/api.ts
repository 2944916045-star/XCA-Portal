import { createPasskeyBrowser } from "../auth/passkey/browser";
import type {
  ActivityAuditEvent,
  ActivityCategoryInput,
  ActivityCategoryPreset,
  ActivityCheckpoint,
  ActivityCheckpointInput,
  ActivityDetail,
  ActivityInput,
  ActivityOrganizer,
  ActivityPass,
  ActivityRegistration,
  ActivityStepUpPurpose,
  ActivityStepUpTarget,
  ActivitySummary,
  ActivityUpdateInput,
  AdminActivityRegistration,
  AttendanceRecord,
  PassportSummary,
  PulseConsoleState,
  PulseDisplayState,
  PulseScanContext,
  PulseSession,
  RegistrationStatus,
} from "./types";

export type ApiResult<T> = { ok: true; data: T } | { ok: false; status: number; code: string };

async function requestJSON<T>(
  url: string,
  init: RequestInit = {},
  expectedUser?: string,
): Promise<ApiResult<T>> {
  const headers = new Headers(init.headers);
  if (init.body && !headers.has("Content-Type")) headers.set("Content-Type", "application/json");
  if (expectedUser) headers.set("X-XCA-Expected-User", expectedUser);
  try {
    const response = await fetch(url, {
      ...init,
      headers,
      credentials: "same-origin",
      cache: "no-store",
    });
    if (response.status === 204) return { ok: true, data: undefined as T };
    const body = (await response.json().catch(() => undefined)) as
      | (T & { error?: { code?: string } })
      | undefined;
    if (response.ok && body !== undefined) return { ok: true, data: body };
    return {
      ok: false,
      status: response.status,
      code: body?.error?.code ?? "service_unavailable",
    };
  } catch {
    return { ok: false, status: 0, code: "service_unavailable" };
  }
}

export function listActivityCategories(signal: AbortSignal) {
  return requestJSON<{ categories: ActivityCategoryPreset[] }>("/api/v1/activity-categories", {
    signal,
  });
}

export function saveActivityCategory(
  names: ActivityCategoryInput,
  expectedUser: string,
  code?: string,
) {
  const path = "/api/v1/admin/activity-categories";
  return requestJSON<ActivityCategoryPreset>(
    code ? `${path}/${encodeURIComponent(code)}` : path,
    { method: code ? "PUT" : "POST", body: JSON.stringify(names) },
    expectedUser,
  );
}

export async function listPublicActivities(params: {
  scope?: string;
  category?: string;
  q?: string;
  featured?: boolean;
  sort?: string;
}) {
  const qs = new URLSearchParams();
  if (params.scope && params.scope !== "all") qs.set("scope", params.scope);
  if (params.category) qs.set("category", params.category);
  if (params.q?.trim()) qs.set("q", params.q.trim());
  if (params.featured) qs.set("featured", "true");
  if (params.sort) qs.set("sort", params.sort);
  const query = qs.toString();
  const res = await requestJSON<{ activities: ActivitySummary[] }>(
    `/api/v1/activities${query ? `?${query}` : ""}`,
  );
  return res.ok ? ({ ok: true, data: res.data.activities } as const) : res;
}

export function getPublicActivity(slug: string) {
  return requestJSON<ActivityDetail>(`/api/v1/activities/${encodeURIComponent(slug)}`);
}

export function registerForActivity(activityId: string, expectedUser?: string) {
  return requestJSON<ActivityRegistration>(
    `/api/v1/activities/${activityId}/register`,
    { method: "POST" },
    expectedUser,
  );
}

export function cancelActivityRegistration(activityId: string, expectedUser?: string) {
  return requestJSON<ActivityRegistration>(
    `/api/v1/activities/${activityId}/register`,
    { method: "DELETE" },
    expectedUser,
  );
}

export function resolvePulseContext(payload: {
  slug: string;
  checkpoint_id?: string;
  qr_token?: string;
  code?: string;
}) {
  return requestJSON<PulseScanContext>("/api/v1/activities/pulse/context", {
    method: "POST",
    body: JSON.stringify(payload),
  });
}

export function submitPulseCheckIn(
  payload: {
    activity_id: string;
    checkpoint_id: string;
    qr_token?: string;
    code?: string;
    step_up_id?: string;
  },
  expectedUser?: string,
) {
  return requestJSON<ActivityPass>(
    "/api/v1/activities/pulse/checkin",
    { method: "POST", body: JSON.stringify(payload) },
    expectedUser,
  );
}

export function getPulseDisplay(
  activityRef: string,
  displayToken?: string,
  checkpointId?: string,
  signal?: AbortSignal,
) {
  const headers: Record<string, string> = {};
  if (displayToken) headers["X-XCA-Pulse-Display"] = displayToken;
  const qs = checkpointId ? `?checkpoint_id=${encodeURIComponent(checkpointId)}` : "";
  return requestJSON<PulseDisplayState>(
    `/api/v1/activities/${encodeURIComponent(activityRef)}/pulse/display${qs}`,
    {
      headers,
      signal,
    },
  );
}

export function getMyPassport(expectedUser?: string) {
  return requestJSON<PassportSummary>("/api/v1/account/activities/passport", {}, expectedUser);
}

export function getMyActivityPass(activityId: string, expectedUser?: string) {
  return requestJSON<ActivityPass>(
    `/api/v1/account/activities/${activityId}/pass`,
    {},
    expectedUser,
  );
}

export async function listAdminActivities(expectedUser?: string, status?: string) {
  const qs = status ? `?status=${encodeURIComponent(status)}` : "";
  const res = await requestJSON<{ activities: ActivitySummary[] }>(
    `/api/v1/admin/activities${qs}`,
    {},
    expectedUser,
  );
  return res.ok ? ({ ok: true, data: res.data.activities } as const) : res;
}

export function getAdminActivity(id: string, expectedUser?: string) {
  return requestJSON<ActivityDetail>(`/api/v1/admin/activities/${id}`, {}, expectedUser);
}

export function createAdminActivity(input: ActivityInput, expectedUser?: string) {
  return requestJSON<ActivityDetail>(
    "/api/v1/admin/activities",
    { method: "POST", body: JSON.stringify(input) },
    expectedUser,
  );
}

export function updateAdminActivity(id: string, input: ActivityUpdateInput, expectedUser?: string) {
  return requestJSON<ActivityDetail>(
    `/api/v1/admin/activities/${id}`,
    { method: "PUT", body: JSON.stringify(input) },
    expectedUser,
  );
}

export function publishAdminActivity(id: string, version: number, expectedUser?: string) {
  return requestJSON<ActivityDetail>(
    `/api/v1/admin/activities/${id}/publish`,
    { method: "POST", body: JSON.stringify({ version }) },
    expectedUser,
  );
}

export function completeAdminActivity(id: string, version: number, expectedUser?: string) {
  return requestJSON<ActivityDetail>(
    `/api/v1/admin/activities/${id}/complete`,
    { method: "POST", body: JSON.stringify({ version }) },
    expectedUser,
  );
}

export function cancelAdminActivity(
  id: string,
  version: number,
  reason: string,
  stepUpId: string,
  expectedUser?: string,
) {
  return requestJSON<ActivityDetail>(
    `/api/v1/admin/activities/${id}/cancel`,
    { method: "POST", body: JSON.stringify({ version, reason, step_up_id: stepUpId }) },
    expectedUser,
  );
}

export function archiveAdminActivity(
  id: string,
  version: number,
  reason: string,
  stepUpId: string,
  expectedUser?: string,
) {
  return requestJSON<ActivityDetail>(
    `/api/v1/admin/activities/${id}/archive`,
    { method: "POST", body: JSON.stringify({ version, reason, step_up_id: stepUpId }) },
    expectedUser,
  );
}

export function addActivityOrganizer(
  id: string,
  userId: string,
  reason: string,
  stepUpId: string,
  expectedUser?: string,
) {
  return requestJSON<ActivityOrganizer>(
    `/api/v1/admin/activities/${id}/organizers`,
    { method: "POST", body: JSON.stringify({ user_id: userId, reason, step_up_id: stepUpId }) },
    expectedUser,
  );
}

export function revokeActivityOrganizer(
  id: string,
  userId: string,
  reason: string,
  stepUpId: string,
  expectedUser?: string,
) {
  return requestJSON<void>(
    `/api/v1/admin/activities/${id}/organizers/${userId}`,
    { method: "DELETE", body: JSON.stringify({ reason, step_up_id: stepUpId }) },
    expectedUser,
  );
}

export function createActivityCheckpoint(
  id: string,
  input: ActivityCheckpointInput,
  expectedUser?: string,
) {
  return requestJSON<ActivityCheckpoint>(
    `/api/v1/admin/activities/${id}/checkpoints`,
    { method: "POST", body: JSON.stringify(input) },
    expectedUser,
  );
}

export function updateActivityCheckpoint(
  checkpoint: ActivityCheckpoint,
  changes: Partial<ActivityCheckpointInput>,
  expectedUser: string,
) {
  // PUT replaces the full checkpoint; keep its access rules, timing windows and grace period.
  // PUT 会替换整个节点，保留原有资格、时间窗口和容错设置。
  const { id, activity_id, session_status: _status, has_history: _history, ...input } = checkpoint;
  return requestJSON<ActivityCheckpoint>(
    `/api/v1/admin/activities/${activity_id}/checkpoints/${id}`,
    { method: "PUT", body: JSON.stringify(Object.assign(input, changes)) },
    expectedUser,
  );
}

export function updateCheckpointRotation(
  checkpoint: ActivityCheckpoint,
  seconds: number,
  expectedUser: string,
) {
  return updateActivityCheckpoint(checkpoint, { rotation_seconds: seconds }, expectedUser);
}

export function deleteActivityCheckpoint(id: string, checkpointId: string, expectedUser: string) {
  return requestJSON<void>(
    `/api/v1/admin/activities/${id}/checkpoints/${checkpointId}`,
    { method: "DELETE" },
    expectedUser,
  );
}

export async function listActivityRegistrations(id: string, expectedUser?: string) {
  const res = await requestJSON<{ registrations: AdminActivityRegistration[] }>(
    `/api/v1/admin/activities/${id}/registrations`,
    {},
    expectedUser,
  );
  return res.ok ? ({ ok: true, data: res.data.registrations } as const) : res;
}

export function adjustActivityRegistration(
  id: string,
  userId: string,
  status: RegistrationStatus,
  reason: string,
  expectedUser?: string,
) {
  return requestJSON<AdminActivityRegistration>(
    `/api/v1/admin/activities/${id}/registrations/${userId}`,
    { method: "PUT", body: JSON.stringify({ status, reason }) },
    expectedUser,
  );
}

export function getPulseConsole(
  id: string,
  checkpointId?: string,
  expectedUser?: string,
  signal?: AbortSignal,
) {
  const qs = checkpointId ? `?checkpoint_id=${encodeURIComponent(checkpointId)}` : "";
  return requestJSON<PulseConsoleState>(
    `/api/v1/admin/activities/${id}/pulse${qs}`,
    { signal },
    expectedUser,
  );
}

export function controlPulseSession(
  id: string,
  checkpointId: string,
  action: "open" | "pause" | "resume" | "close",
  expectedUser?: string,
) {
  return requestJSON<PulseSession>(
    `/api/v1/admin/activities/${id}/pulse/checkpoints/${checkpointId}/${action}`,
    { method: "POST" },
    expectedUser,
  );
}

export function rotatePulseProjectionToken(id: string, expectedUser?: string) {
  return requestJSON<{ display_token: string; expires_at: string }>(
    `/api/v1/admin/activities/${id}/pulse/projection-token`,
    { method: "POST" },
    expectedUser,
  );
}

export function revokePulseProjectionToken(id: string, expectedUser?: string) {
  return requestJSON<void>(
    `/api/v1/admin/activities/${id}/pulse/projection-token`,
    { method: "DELETE" },
    expectedUser,
  );
}

export function manualActivityAttendance(
  id: string,
  payload: {
    checkpoint_id: string;
    user_id: string;
    is_late: boolean;
    reason: string;
    step_up_id: string;
  },
  expectedUser?: string,
) {
  return requestJSON<AttendanceRecord>(
    `/api/v1/admin/activities/${id}/attendance/manual`,
    { method: "POST", body: JSON.stringify(payload) },
    expectedUser,
  );
}

export function revokeActivityAttendance(
  id: string,
  attendanceId: string,
  reason: string,
  stepUpId: string,
  expectedUser?: string,
) {
  return requestJSON<AttendanceRecord>(
    `/api/v1/admin/activities/${id}/attendance/${attendanceId}/revoke`,
    { method: "POST", body: JSON.stringify({ reason, step_up_id: stepUpId }) },
    expectedUser,
  );
}

export async function listActivityAudit(activityId?: string, expectedUser?: string) {
  const qs = activityId ? `?activity_id=${encodeURIComponent(activityId)}` : "";
  const res = await requestJSON<{ events: ActivityAuditEvent[] }>(
    `/api/v1/admin/activities/audit${qs}`,
    {},
    expectedUser,
  );
  return res.ok ? ({ ok: true, data: res.data.events } as const) : res;
}

export async function runActivityStepUp(
  purpose: ActivityStepUpPurpose,
  method: "passkey" | "email_otp",
  target: ActivityStepUpTarget,
  expectedUser?: string,
): Promise<ApiResult<string>> {
  const browser = createPasskeyBrowser();
  if (method === "passkey" && !browser.supported()) {
    return { ok: false, status: 400, code: "invalid_or_expired_step_up" };
  }
  const opts = await requestJSON<{
    step_up_id?: string;
    flow_id?: string;
    publicKey?: Record<string, unknown>;
  }>(
    "/api/v1/activities/step-up/options",
    { method: "POST", body: JSON.stringify({ purpose, method, target }) },
    expectedUser,
  );
  if (!opts.ok) return opts;
  if (method === "email_otp" && opts.data.step_up_id) {
    return { ok: true, data: opts.data.step_up_id };
  }
  if (!opts.data.flow_id || !opts.data.publicKey) {
    return { ok: false, status: 503, code: "service_unavailable" };
  }
  const assertion = await browser.get(opts.data.publicKey as never, new AbortController().signal);
  if (!assertion.ok) {
    return { ok: false, status: 400, code: "invalid_or_expired_step_up" };
  }
  const verified = await requestJSON<void>(
    "/api/v1/activities/step-up/verify",
    {
      method: "POST",
      body: JSON.stringify({
        purpose,
        flow_id: opts.data.flow_id,
        target,
        credential: assertion.value,
      }),
    },
    expectedUser,
  );
  if (!verified.ok) return verified;
  return { ok: true, data: opts.data.flow_id };
}
