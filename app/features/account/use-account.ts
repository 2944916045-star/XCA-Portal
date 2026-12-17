import { computed, onBeforeUnmount, onMounted, ref, shallowRef, watch } from "vue";
import { type AuthClient, type AuthSnapshot, getAuthClient } from "../auth/session/client";
import {
  type AccountOverview,
  type AccountProfile,
  type AccountReply,
  type CodeReply,
  type CodeTarget,
  getAccount,
  requestProfileCode,
  updateProfile,
} from "./client";
import { ProfileCodes } from "./profile-codes";
import { ProfileDraft, type SaveAttempt } from "./profile-draft";

type AccountState = "checking" | "guest" | "ready" | "unavailable";
export type ProfileNotice =
  | "saved"
  | "invalidCode"
  | "rateLimited"
  | "badProfile"
  | "loginUnavailable"
  | "saveFailed"
  | "saveUncertain"
  | "writeCoordinationUnavailable";
type Owner = { id: string; life: AbortController };
type Read = { cancellation: AbortController; settled: Promise<void> };
type SavedReply = AccountReply<AccountProfile>;

export class AccountController {
  readonly status = ref<AccountState>("checking");
  readonly setupRequired = ref(false);
  readonly info = shallowRef<AccountOverview>();
  private readonly editor = new ProfileDraft();
  readonly draft = this.editor.value;
  readonly writesReady = ref<boolean>();
  readonly saving = ref(false);
  readonly refreshing = ref(false);
  readonly notice = ref<ProfileNotice>();
  readonly codes = new ProfileCodes();
  readonly newEmail = this.editor.newEmail;
  readonly emailTarget = this.editor.emailTarget;
  readonly validationShown = this.editor.validationShown;
  readonly dirty = this.editor.dirty;
  readonly conflict = computed(() => this.editor.conflictsWith(this.info.value?.profile));
  readonly conflictReady = computed(
    () =>
      this.conflict.value &&
      this.status.value === "ready" &&
      !this.refreshing.value &&
      this.editor.hasNewVersion(this.info.value?.profile),
  );

  private readonly stopCodes = watch(
    [this.dirty, this.newEmail, this.conflict, () => this.info.value?.profile.version],
    () => {
      this.codes.reset();
      if (
        this.notice.value === "saved" ||
        this.notice.value === "invalidCode" ||
        this.notice.value === "rateLimited"
      )
        this.notice.value = undefined;
    },
    { flush: "sync" },
  );

  private readonly life = new AbortController();
  private read: Read | undefined;
  private owner: Owner | undefined;
  private unsub: (() => void) | undefined;
  private stop: (() => void) | undefined;
  private retrying: Promise<void> | undefined;
  private profileRevision = 0;

  constructor(
    private readonly auth: AuthClient,
    private readonly fetchAccount = getAccount,
    private readonly putProfile = updateProfile,
    private readonly postCode = requestProfileCode,
  ) {}

  start() {
    if (this.stop || this.life.signal.aborted) return;
    const status = this.auth.getSnapshot().status;
    this.unsub = this.auth.subscribe(this.sessionChanged);
    this.stop = this.auth.start();
    void this.auth.canCoordinateWrites().then((ready) => {
      if (!this.life.signal.aborted) this.writesReady.value = ready;
    });
    if (status === "authenticated" || status === "guest" || status === "error") void this.retry();
  }

  dispose() {
    this.life.abort();
    this.unsub?.();
    this.stop?.();
    this.stopCodes();
    this.codes.reset();
    this.clear();
  }

  discard = () => {
    if (this.info.value) this.editor.confirm(this.info.value.profile);
    this.codes.reset();
    this.notice.value = undefined;
  };

  acceptLatest = () => {
    if (this.conflictReady.value) this.discard();
  };

  keepDraft = () => {
    if (this.conflictReady.value && this.editor.keep(this.info.value?.profile)) {
      this.notice.value = undefined;
    }
  };

  private abortRead() {
    this.read?.cancellation.abort();
    this.read = undefined;
    this.refreshing.value = false;
  }

  private clear() {
    this.abortRead();
    this.owner?.life.abort();
    this.owner = undefined;
    this.info.value = undefined;
    this.setupRequired.value = false;
    this.editor.clear();
    this.notice.value = undefined;
    this.saving.value = false;
  }

  private guest() {
    this.clear();
    this.status.value = "guest";
  }

  private acceptAccount(account: AccountOverview) {
    const keepDraft = this.dirty.value;
    this.info.value = account;
    if (!keepDraft) this.editor.reset(account.profile);
    this.status.value = "ready";
    if (this.editor.reconcile(account.profile)) this.notice.value = "saved";
  }

  private async performRead(owner: Owner, cancellation: AbortController) {
    // clear() cancels the current read before releasing its owner.
    // clear() 先取消当前读取，再释放所属账号。
    const { signal } = cancellation;
    if (signal.aborted) return;
    let result: AccountReply<AccountOverview>;
    try {
      result = await this.fetchAccount(signal);
    } catch {
      result = { ok: false, code: "unavailable" };
    }
    if (signal.aborted || this.owner !== owner) return;
    this.read = undefined;
    this.refreshing.value = false;
    if (!result.ok) {
      if (result.code === "unauthenticated") this.guest();
      else this.status.value = "unavailable";
      return;
    }
    if (result.value.account.id !== owner.id) {
      this.clear();
      this.status.value = "unavailable";
      return;
    }
    this.acceptAccount(result.value);
  }

  private load(owner: Owner, replace = false): Promise<void> {
    if (this.read && !replace) return this.read.settled;
    this.abortRead();
    const cancellation = new AbortController();
    if (!this.info.value) this.status.value = "checking";
    this.refreshing.value = true;
    const settled = Promise.resolve().then(() => this.performRead(owner, cancellation));
    this.read = { cancellation, settled };
    return settled;
  }

  private sessionChanged = (next: AuthSnapshot) => {
    if (next.status === "guest") {
      this.guest();
      return;
    }
    if (next.status === "error") {
      this.abortRead();
      this.status.value = "unavailable";
      return;
    }
    if (next.status !== "authenticated" || !next.identity) {
      this.abortRead();
      this.status.value = "checking";
      return;
    }
    if (
      next.needsReconciliation &&
      this.status.value === "ready" &&
      this.owner?.id === next.identity.user_id
    )
      return;
    if (this.owner?.id !== next.identity.user_id) {
      this.clear();
      this.owner = { id: next.identity.user_id, life: new AbortController() };
    }
    this.setupRequired.value = next.identity.profile_setup_required === true;
    const revision = next.profileRevision ?? 0;
    const profileChanged = revision !== this.profileRevision;
    this.profileRevision = revision;
    if (!this.saving.value) void this.load(this.owner, profileChanged);
  };

  retry = (): Promise<void> => {
    this.retrying ??= this.verifyAndReload().finally(() => {
      this.retrying = undefined;
    });
    return this.retrying;
  };

  private async verifyAndReload() {
    this.abortRead();
    if (!this.info.value) this.status.value = "checking";
    try {
      const result = await this.auth.getSession(this.life.signal);
      if (this.life.signal.aborted) return;
      if (result.ok && result.value?.user_id === this.owner?.id && this.owner)
        await this.load(this.owner);
      else if (!result.ok && !this.read && this.auth.getSnapshot().status === "error")
        this.status.value = "unavailable";
    } catch {
      if (!this.life.signal.aborted) this.status.value = "unavailable";
    }
  }

  private async coordinate<T>(owner: Owner, signal: AbortSignal, submit: () => Promise<T>) {
    const outcome = await this.auth.coordinateSensitive(async () => {
      const session = await this.auth.getSession(signal);
      if (
        signal.aborted ||
        this.owner !== owner ||
        !session.ok ||
        session.value?.user_id !== owner.id
      )
        return;
      return submit();
    }, signal);
    if (signal.aborted || this.owner !== owner) return;
    if (outcome.ok) return outcome.value;
    if (outcome.code === "write_coordination_unavailable") {
      this.writesReady.value = false;
      this.notice.value = "writeCoordinationUnavailable";
    }
  }

  requestCode = async (target: CodeTarget) => {
    const owner = this.owner;
    const profile = this.info.value?.profile;
    const newEmail = this.emailTarget.value;
    if (
      !owner ||
      !profile ||
      !newEmail ||
      this.status.value !== "ready" ||
      !this.writesReady.value ||
      this.saving.value ||
      this.conflict.value
    )
      return;
    const signal = this.codes.begin(target);
    if (!signal) return;
    this.notice.value = undefined;
    const version = profile.version;
    const input = { target, version, new_email: newEmail };
    let reply: CodeReply | undefined;
    try {
      reply = await this.coordinate(owner, signal, () => this.postCode(input, signal));
    } catch {
      if (!signal.aborted) this.codes.finish(target);
      return;
    }
    if (signal.aborted || this.owner !== owner) return;
    if (reply && !reply.ok && reply.code === "unauthenticated") this.guest();
    else if (reply && !reply.ok && reply.code === "conflict") this.rejectVersion(owner, version);
    else this.codes.finish(target, reply);
  };

  private rejectVersion(owner: Owner, version: number) {
    this.editor.reject(version);
    void this.load(owner, true);
  }

  private profileFailure(
    reply: Extract<SavedReply, { ok: false }>,
    owner: Owner,
    attempt: SaveAttempt,
  ) {
    const { code } = reply;
    if (code === "unauthenticated") {
      this.guest();
    } else if (code === "invalid" || code === "loginUnavailable") {
      this.notice.value = code === "invalid" ? "badProfile" : code;
    } else if (code === "invalidCode") {
      this.codes.fields.current.code = "";
      this.codes.fields.new.code = "";
      this.notice.value = "invalidCode";
    } else if (code === "rateLimited") {
      this.codes.pauseSave(reply.retryAfterSeconds);
      this.notice.value = "rateLimited";
    } else if (code === "conflict") {
      this.rejectVersion(owner, attempt.version);
    } else {
      this.codes.reset();
      this.editor.markUncertain(attempt);
      this.notice.value = "saveUncertain";
      void this.load(owner, true);
    }
  }

  private confirmSave(owner: Owner, reply: SavedReply | undefined, attempt: SaveAttempt) {
    if (!reply) {
      if (this.writesReady.value) this.notice.value = "saveFailed";
      return;
    }
    if (!reply.ok) {
      this.profileFailure(reply, owner, attempt);
      return;
    }
    if (!this.info.value) return;
    this.abortRead();
    this.info.value = { ...this.info.value, profile: reply.value };
    this.editor.confirm(reply.value);
    this.notice.value = "saved";
  }

  private async write(owner: Owner, attempt: SaveAttempt) {
    const signal = owner.life.signal;
    let sent = false;
    try {
      const reply = await this.coordinate(owner, signal, async () => {
        const input = this.codes.input(attempt);
        if (!input || this.conflict.value) return;
        sent = true;
        return this.putProfile(input, signal);
      });
      if (signal.aborted || this.owner !== owner) return;
      this.confirmSave(owner, reply, attempt);
    } catch {
      if (!signal.aborted) {
        if (sent) this.profileFailure({ ok: false, code: "unavailable" }, owner, attempt);
        else this.notice.value = "saveFailed";
      }
    } finally {
      if (this.owner === owner) this.saving.value = false;
      if (sent) {
        void this.auth.refreshIdentityAfterProfileUpdate(signal).catch(() => undefined);
      }
    }
  }

  save = async () => {
    const owner = this.owner;
    const blocked =
      !this.writesReady.value || this.saving.value || !this.dirty.value || this.conflict.value;
    if (!owner || blocked || this.status.value !== "ready") return;
    this.notice.value = undefined;
    const attempt = this.editor.prepare(this.setupRequired.value);
    if (!attempt || (attempt.newEmail && !this.codes.ready())) return;
    this.saving.value = true;
    await this.write(owner, attempt);
  };
}

export function useAccount() {
  const account = new AccountController(getAuthClient());
  onMounted(() => account.start());
  onBeforeUnmount(() => account.dispose());
  return account;
}
