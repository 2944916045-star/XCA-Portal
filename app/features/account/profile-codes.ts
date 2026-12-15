import { reactive } from "vue";
import type { CodeReply, CodeTarget } from "./client";
import type { ProfileInput, Verification } from "./profile";
import type { SaveAttempt } from "./profile-draft";

interface CodeField {
  code: string;
  flowId: string;
  expiresAt: number;
  retryAt: number;
  cooldown: number;
  sending: boolean;
  error?:
    | "auth.rateLimited"
    | "auth.invalidCode"
    | "accountCenter.codeFailed"
    | "accountCenter.badProfile";
}

function emptyField(): CodeField {
  return {
    code: "",
    flowId: "",
    expiresAt: 0,
    retryAt: 0,
    cooldown: 0,
    sending: false,
  };
}

function complete(field: CodeField) {
  return field.expiresAt > Date.now() && /^\d{6}$/.test(field.code);
}

// Proofs live only for this edit; neither draft reconciliation nor tab notifications need them.
// 验证凭据仅用于本次编辑，草稿比对和标签页通知均不需要这些凭据。
export class ProfileCodes {
  readonly fields = reactive({ current: emptyField(), new: emptyField() });
  readonly save = reactive({ retryAt: 0, cooldown: 0 });
  private pending?: AbortController;
  private timer?: ReturnType<typeof setInterval>;

  get sending() {
    return this.fields.current.sending || this.fields.new.sending;
  }

  ready(verification: Verification) {
    return (
      !this.sending &&
      !this.save.cooldown &&
      (!verification ||
        (complete(this.fields.current) &&
          (verification === "current" || complete(this.fields.new))))
    );
  }

  input(attempt: SaveAttempt, verification: Verification): ProfileInput | undefined {
    if (!this.ready(verification)) return;
    const { email, ...fields } = attempt.prepared;
    const input: ProfileInput = { ...fields, version: attempt.version };
    const { current, new: replacement } = this.fields;
    if (verification) {
      input.flow_id = current.flowId;
      input.code = current.code;
    }
    if (verification === "both") {
      input.new_email = email;
      input.new_flow_id = replacement.flowId;
      input.new_code = replacement.code;
    }
    return input;
  }

  edit(target: CodeTarget, code: string) {
    const field = this.fields[target];
    if (field.flowId && !field.sending) field.code = code;
  }

  begin(target: CodeTarget) {
    const field = this.fields[target];
    if (this.sending || field.retryAt > Date.now()) return;
    field.sending = true;
    field.error = undefined;
    this.pending = new AbortController();
    return this.pending.signal;
  }

  finish(target: CodeTarget, reply?: CodeReply) {
    const field = this.fields[target];
    this.pending = undefined;
    field.sending = false;
    if (reply?.retryAfterSeconds) field.retryAt = Date.now() + reply.retryAfterSeconds * 1000;
    if (reply?.ok) {
      field.code = "";
      field.flowId = reply.value.flow_id;
      field.expiresAt = Date.parse(reply.value.expires_at);
      field.error = undefined;
    } else if (reply?.code === "rateLimited") field.error = "auth.rateLimited";
    else if (reply?.code === "invalid") field.error = "accountCenter.badProfile";
    else if (reply?.code === "invalidCode") field.error = "auth.invalidCode";
    else field.error = "accountCenter.codeFailed";
    this.syncTime();
  }

  pauseSave(seconds?: number) {
    if (!seconds) return;
    this.save.retryAt = Date.now() + seconds * 1000;
    this.syncTime();
  }

  private syncTime = () => {
    const now = Date.now();
    const remaining = (deadline: number) => Math.max(0, Math.ceil((deadline - now) / 1000));
    this.save.cooldown = remaining(this.save.retryAt);
    let active = this.save.cooldown > 0;
    for (const field of [this.fields.current, this.fields.new]) {
      field.cooldown = remaining(field.retryAt);
      if (field.flowId && field.expiresAt <= now) {
        field.flowId = "";
        field.code = "";
        field.error = "auth.invalidCode";
      }
      if (field.flowId || field.cooldown) active = true;
    }
    if (active) this.timer ??= setInterval(this.syncTime, 1000);
    else this.stopTimer();
  };

  private stopTimer() {
    clearInterval(this.timer);
    this.timer = undefined;
  }

  reset() {
    this.pending?.abort();
    this.pending = undefined;
    this.stopTimer();
    this.save.retryAt = 0;
    this.save.cooldown = 0;
    this.fields.current = emptyField();
    this.fields.new = emptyField();
  }
}
