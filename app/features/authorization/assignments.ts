import type { components } from "../../../backend/api/openapi.generated";
import { isUUID } from "../../utils/uuid";
import { createPasskeyBrowser, type PasskeyBrowser } from "../auth/passkey/browser";
import { type AuthClient, type AuthSnapshot, getAuthClient } from "../auth/session/client";
import { type Fetcher, send } from "../auth/session/http";
import { invalidatePermissions } from "../auth/session/tab-sync";
import {
  type AssignmentObservation,
  type AssignmentRequest,
  assignmentsPath,
  confirmedAssignment,
  observeAssignment,
} from "./assignment-records";
import {
  type AssignmentCode,
  AssignmentFailure,
  assignmentOptions,
  type BoundIntent,
  boundIntent,
  rejection,
  type StepUpMethod,
  verifyAssignment,
} from "./assignment-step-up";
import { validAdminReason } from "./reason";
import { isDelegableRole, isRoleBundle } from "./role-presets";
import { forSubject } from "./subject-fetch";

export type { AssignmentRequest } from "./assignment-records";
export type AssignmentOutcome =
  | { status: "applied"; assignmentId: string }
  | { status: "applied"; assignmentIds: string[] }
  | { status: "rejected"; code: AssignmentCode }
  | { status: "uncertain"; observation: AssignmentObservation };
export interface AssignmentOperation {
  submit(method?: StepUpMethod): Promise<AssignmentOutcome>;
  cancel(): void;
}

type Session = Pick<AuthClient, "getSnapshot" | "subscribe" | "getSession" | "coordinateSensitive">;
type Browser = Pick<PasskeyBrowser, "get" | "supported">;

function subject(snapshot: AuthSnapshot) {
  if (snapshot.status === "authenticated" && !snapshot.needsReconciliation)
    return snapshot.identity?.user_id;
}

function unavailable(code: AssignmentCode): AssignmentOperation {
  return {
    submit: async () => ({ status: "rejected", code }),
    cancel() {},
  };
}

function copyIntent(request: AssignmentRequest): AssignmentRequest | undefined {
  const { userId, action, role, bundle } = request;
  const reason = request.reason.trim();
  if (!isUUID(userId) || !validAdminReason(reason)) return;
  if (bundle !== undefined) {
    if (action !== "grant" || role !== undefined || !isRoleBundle(bundle)) return;
    return { action, userId, bundle, reason };
  }
  if (role !== undefined && !isDelegableRole(role)) return;
  if (action === "grant") return { action, userId, role, reason };
  if (action === "revoke" && isUUID(request.assignmentId))
    return { action, userId, role, reason, assignmentId: request.assignmentId };
}

class Attempt {
  private readonly selection = new AbortController();
  private readonly owner = new AbortController();
  private readonly signal = AbortSignal.any([this.selection.signal, this.owner.signal]);
  private readonly unsubscribe: () => void;
  private started = false;
  dispatched = false;

  constructor(
    private readonly input: AssignmentRequest,
    private readonly actor: string,
    private readonly auth: Session,
    private readonly fetcher: Fetcher,
    private readonly browser: Browser,
    private readonly release: (attempt: Attempt) => void,
  ) {
    this.unsubscribe = auth.subscribe((next) => {
      if (subject(next) === actor) return;
      this.owner.abort();
      if (!this.started) this.close();
    });
  }

  private close() {
    this.unsubscribe();
    this.release(this);
  }

  cancel = () => {
    this.selection.abort();
    if (!this.started) this.close();
  };

  private async verifyOwner(signal: AbortSignal) {
    signal.throwIfAborted();
    const session = await this.auth.getSession(signal);
    if (!session.ok) throw new AssignmentFailure("service_unavailable");
    if (session.value?.user_id !== this.actor || subject(this.auth.getSnapshot()) !== this.actor)
      throw new AssignmentFailure("session_changed");
    signal.throwIfAborted();
  }

  private async guarded<T>(task: () => Promise<T>): Promise<T> {
    const result = await this.auth.coordinateSensitive(async () => {
      await this.verifyOwner(this.signal);
      return task();
    }, this.signal);
    if (!result.ok)
      throw new AssignmentFailure(
        result.code === "write_coordination_unavailable" ? result.code : "service_unavailable",
      );
    return result.value;
  }

  private async run(method: StepUpMethod) {
    const binding = boundIntent(this.input);
    const options = await this.guarded(async () => {
      if (method === "passkey" && !this.browser.supported())
        throw new AssignmentFailure("unsupported");
      if (this.input.action === "revoke") {
        const target = await observeAssignment(this.fetcher, this.input, this.signal, true);
        if (target.state === "unauthenticated")
          throw new AssignmentFailure("authentication_required");
        if (target.state === "denied") throw new AssignmentFailure("permission_denied");
        if (target.state !== "active")
          throw new AssignmentFailure(
            target.state === "unknown" ? "service_unavailable" : "assignment_not_found",
          );
      }
      return assignmentOptions(this.fetcher, binding, method, this.signal);
    });
    this.signal.throwIfAborted();
    if (options.method === "email_otp")
      return this.guarded(() => this.consume(options.proof, binding));
    // Leave the D1 lock free while the user interacts with the authenticator.
    // 等待用户操作认证器期间不占用 D1 写锁。
    const assertion = await this.browser.get(options.publicKey, this.signal);
    if (!assertion.ok) throw new AssignmentFailure(assertion.code);
    return this.guarded(async () => {
      await verifyAssignment(this.fetcher, binding, options.flowId, assertion.value, this.signal);
      return this.consume(options.flowId, binding);
    });
  }

  private async observe(): Promise<AssignmentObservation> {
    const signal = this.owner.signal;
    try {
      await this.verifyOwner(signal);
      const state = await observeAssignment(
        this.fetcher,
        this.input,
        signal,
        this.input.action === "grant",
      );
      await this.verifyOwner(signal);
      return state;
    } catch {
      return { state: "unknown" };
    }
  }

  private async consume(proof: string, binding: BoundIntent): Promise<AssignmentOutcome> {
    this.signal.throwIfAborted();
    const input = this.input;
    const grant = binding.purpose !== "rbac_revoke";
    const body = { reason: input.reason, step_up_id: proof };
    const change = grant
      ? ({ ...binding.target, ...body } satisfies
          | components["schemas"]["RBACGrant"]
          | components["schemas"]["RBACBundleGrant"])
      : body;
    const path = !grant
      ? `${assignmentsPath}/${binding.target.assignment_id}`
      : binding.purpose === "rbac_bundle"
        ? `${assignmentsPath}/bundle`
        : assignmentsPath;
    const fetcher: Fetcher = grant
      ? this.fetcher
      : (path, init) => this.fetcher(path, { ...init, method: "DELETE" });
    this.dispatched = true;
    try {
      const reply = await send(fetcher, path, change, this.signal, 12_000);
      const failure = rejection(reply);
      if (failure) throw failure;
      if (reply?.response.status === (grant ? 201 : 200) && !this.signal.aborted) {
        const confirmed = confirmedAssignment(reply.body, input, this.actor);
        if (confirmed) return { status: "applied", ...confirmed };
      }
    } catch (error) {
      if (error instanceof AssignmentFailure) throw error;
    }
    return { status: "uncertain", observation: await this.observe() };
  }

  submit = async (method: StepUpMethod = "passkey"): Promise<AssignmentOutcome> => {
    if (this.started) return { status: "rejected", code: "already_submitted" };
    this.started = true;
    try {
      this.signal.throwIfAborted();
      const result = await this.run(method);
      invalidatePermissions();
      if (this.owner.signal.aborted)
        return { status: "uncertain", observation: { state: "unknown" } };
      return result;
    } catch (error) {
      const code = this.owner.signal.aborted
        ? "session_changed"
        : this.selection.signal.aborted
          ? "cancelled"
          : error instanceof AssignmentFailure
            ? error.code
            : "service_unavailable";
      if (code === "permission_denied" || code === "authentication_required")
        invalidatePermissions();
      return { status: "rejected", code };
    } finally {
      this.close();
    }
  };
}

export class RoleAssignmentWorkflow {
  private current?: Attempt;

  constructor(
    private readonly auth: Session = getAuthClient(),
    private readonly fetcher: Fetcher = fetch,
    private readonly browser: Browser = createPasskeyBrowser(),
  ) {}

  prepare(request: AssignmentRequest): AssignmentOperation {
    if (this.current?.dispatched) return unavailable("busy");
    this.current?.cancel();
    const input = copyIntent(request);
    if (!input) return unavailable("invalid_request");
    const actor = subject(this.auth.getSnapshot());
    if (!isUUID(actor)) return unavailable("authentication_required");
    if (actor === input.userId) return unavailable("permission_denied");
    const attempt = new Attempt(
      input,
      actor,
      this.auth,
      forSubject(this.fetcher, actor),
      this.browser,
      (done) => {
        if (this.current === done) this.current = undefined;
      },
    );
    this.current = attempt;
    return { submit: attempt.submit, cancel: attempt.cancel };
  }
}
