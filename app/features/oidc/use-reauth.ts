import { computed, ref } from "vue";
import type { MessageKey } from "../../i18n";
import { currentRequest, type RequestContext } from "./interaction";
import { reauthenticate, requestOtp } from "./reauth";

export type ReauthAction = "passkey" | "request" | "verify";

function countdown() {
  const seconds = ref(0);
  let timer: number | undefined;
  function start(duration: number) {
    window.clearInterval(timer);
    timer = undefined;
    seconds.value = duration;
    if (!duration) return;
    const deadline = Date.now() + duration * 1000;
    timer = window.setInterval(() => {
      seconds.value = Math.max(0, Math.ceil((deadline - Date.now()) / 1000));
      if (!seconds.value) start(0);
    }, 1000);
  }
  return { seconds, start };
}

export class ReauthForm {
  private readonly flowId = ref("");
  private readonly resend = countdown();
  private readonly limit = countdown();
  private attempt: AbortController | undefined;
  readonly resendIn = this.resend.seconds;
  readonly retryIn = this.limit.seconds;
  readonly code = ref("");
  readonly awaitingCode = computed(() => Boolean(this.flowId.value));
  readonly validCode = computed(() => this.awaitingCode.value && /^\d{6}$/.test(this.code.value));
  readonly pending = ref<ReauthAction>();
  readonly notice = ref<MessageKey>();

  clear() {
    this.attempt?.abort();
    this.attempt = undefined;
    this.pending.value = undefined;
    this.notice.value = undefined;
    this.code.value = "";
    this.flowId.value = "";
    this.resend.start(0);
    this.limit.start(0);
  }

  async run(
    context: RequestContext,
    action: ReauthAction,
  ): Promise<"invalid" | "blocked" | "verified" | undefined> {
    if (this.pending.value || this.retryIn.value) return;
    if (action === "request" && this.resendIn.value) return;
    if (action === "verify" && !this.validCode.value) return;
    const otp =
      action === "verify" ? { flow_id: this.flowId.value, code: this.code.value } : undefined;
    this.code.value = "";
    this.notice.value = undefined;
    this.pending.value = action;
    this.attempt = new AbortController();
    const { signal } = this.attempt;
    try {
      const result =
        action === "request"
          ? await requestOtp(context, signal)
          : await reauthenticate(context, signal, otp);
      if (signal.aborted || currentRequest("authorize") !== context.request) return;
      if (result === "invalid" || result === "blocked" || result === "verified") return result;
      if (typeof result === "string") this.notice.value = result;
      else if ("flowId" in result) {
        this.flowId.value = result.flowId;
        this.resend.start(result.resend);
      } else if (result.retry) this.limit.start(result.retry);
      else this.notice.value = "auth.rateLimited";
    } catch (error) {
      if (!signal.aborted) throw error;
    } finally {
      if (this.attempt?.signal === signal) {
        this.attempt = undefined;
        this.pending.value = undefined;
      }
    }
  }
}
