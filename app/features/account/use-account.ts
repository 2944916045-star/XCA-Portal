import { computed, onBeforeUnmount, onMounted, ref, shallowRef } from "vue";
import { type AuthClient, type AuthSnapshot, getAuthClient } from "../auth/session/client";
import {
  type AccountFailure,
  type AccountOverview,
  type AccountProfile,
  type AccountReply,
  getAccount,
  updateProfile,
} from "./client";
import { ProfileDraft, type SaveAttempt } from "./profile-draft";

type AccountState = "checking" | "guest" | "ready" | "unavailable";
type Notice =
  | "saved"
  | "badProfile"
  | "saveFailed"
  | "saveUncertain"
  | "writeCoordinationUnavailable";
type Owner = { user: string; life: AbortController };
type Read = { cancellation: AbortController; settled: Promise<void> };
type SavedReply = AccountReply<AccountProfile>;

export class AccountController {
  readonly status = ref<AccountState>("checking");
  readonly info = shallowRef<AccountOverview>();
  private readonly editor = new ProfileDraft();
  readonly draft = this.editor.value;
  readonly writesReady = ref<boolean>();
  readonly saving = ref(false);
  readonly refreshing = ref(false);
  readonly notice = ref<Notice>();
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
    this.clear();
  }

  discard = () => {
    if (this.info.value) this.editor.reset(this.info.value.profile);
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
    const signal = AbortSignal.any([owner.life.signal, cancellation.signal]);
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
    if (result.value.account.login_name !== owner.user) {
      this.clear();
      this.status.value = "unavailable";
      return;
    }
    if (this.info.value && this.info.value.account.id !== result.value.account.id) {
      this.clear();
      this.owner = { user: owner.user, life: new AbortController() };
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
    if (this.owner?.user !== next.identity.user) {
      this.clear();
      this.owner = { user: next.identity.user, life: new AbortController() };
    }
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
      if (result.ok && result.value?.user === this.owner?.user && this.owner)
        await this.load(this.owner);
      else if (!result.ok && !this.read && this.auth.getSnapshot().status === "error")
        this.status.value = "unavailable";
    } catch {
      if (!this.life.signal.aborted) this.status.value = "unavailable";
    }
  }

  private profileFailure(code: AccountFailure, owner: Owner, attempt: SaveAttempt) {
    if (code === "unauthenticated") {
      this.guest();
    } else if (code === "invalid") {
      this.notice.value = "badProfile";
    } else if (code === "conflict") {
      this.editor.reject(attempt);
      void this.load(owner, true);
    } else {
      this.editor.markUncertain(attempt);
      this.notice.value = "saveUncertain";
      void this.load(owner, true);
    }
  }

  private confirmSave(owner: Owner, reply: SavedReply | undefined, attempt: SaveAttempt) {
    if (!reply) {
      this.notice.value = "saveFailed";
      return;
    }
    if (!reply.ok) {
      this.profileFailure(reply.code, owner, attempt);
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
      const outcome = await this.auth.coordinateSensitive(async () => {
        const session = await this.auth.getSession(signal);
        if (!session.ok || session.value?.user !== owner.user) return;
        sent = true;
        return this.putProfile({ ...attempt.prepared, version: attempt.version }, signal);
      }, signal);
      if (signal.aborted || this.owner !== owner) return;
      if (outcome.ok) this.confirmSave(owner, outcome.value, attempt);
      else if (outcome.code === "write_coordination_unavailable") {
        this.writesReady.value = false;
        this.notice.value = "writeCoordinationUnavailable";
      } else {
        this.notice.value = "saveFailed";
      }
    } catch {
      if (!signal.aborted) {
        if (sent) this.profileFailure("unavailable", owner, attempt);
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
    const attempt = this.editor.prepare();
    if (!attempt) return;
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
