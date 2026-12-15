<script setup lang="ts">
import { UiButton, UiNotice } from "@neoverse-ui/vue";
import { nextTick, onBeforeUnmount, onMounted, ref } from "vue";
import { parsePulseQR } from "~/features/activity/participation";
import type { MessageKey } from "~/i18n";

const props = defineProps<{ slug?: string }>();
const emit = defineEmits<{ scanned: [slug: string, token: string] }>();
const { t } = useSiteLocale();
const video = ref<HTMLVideoElement>();
const picker = ref<HTMLInputElement>();
const mode = ref<"camera" | "image">();
const error = ref<MessageKey>();
let stream: MediaStream | undefined;
let timeout: number | undefined;
let attempt = 0;

function stop() {
  attempt++;
  window.clearTimeout(timeout);
  for (const track of stream?.getTracks() ?? []) track.stop();
  if (video.value) video.value.srcObject = null;
  stream = undefined;
  mode.value = undefined;
}

async function decoder() {
  const { default: jsQR } = await import("jsqr");
  const canvas = document.createElement("canvas");
  const ctx = canvas.getContext("2d", { willReadFrequently: true });
  if (!ctx) throw new Error("Canvas unavailable");
  return (source: HTMLVideoElement | ImageBitmap, width: number, height: number) => {
    const scale = Math.min(1, 960 / Math.max(width, height));
    const w = Math.round(width * scale);
    const h = Math.round(height * scale);
    if (!w || !h) return;
    if (canvas.width !== w || canvas.height !== h) {
      canvas.width = w;
      canvas.height = h;
    }
    ctx.drawImage(source, 0, 0, w, h);
    return jsQR(ctx.getImageData(0, 0, w, h).data, w, h, { inversionAttempts: "dontInvert" })?.data;
  };
}

function accept(value: string) {
  stop();
  const result = parsePulseQR(value, window.location.origin);
  if (!result) error.value = "activity.scan.invalid";
  else if (props.slug && props.slug !== result.slug) error.value = "activity.scan.wrongActivity";
  else emit("scanned", result.slug, result.token);
}

async function start() {
  if (!navigator.mediaDevices?.getUserMedia) {
    error.value = "activity.scan.unavailable";
    return;
  }
  const current = ++attempt;
  mode.value = "camera";
  error.value = undefined;
  try {
    const camera = await navigator.mediaDevices.getUserMedia({
      video: { facingMode: { ideal: "environment" } },
      audio: false,
    });
    // A permission prompt can outlive the dialog, tab visibility or account.
    // 授权返回时，弹窗可能已关闭、页面可能已隐藏或账户已经切换。
    if (current !== attempt) {
      for (const track of camera.getTracks()) track.stop();
      return;
    }
    stream = camera;
    await nextTick();
    const preview = video.value;
    if (!preview || current !== attempt) return;
    preview.srcObject = camera;
    const [decode] = await Promise.all([decoder(), preview.play()]);
    const readFrame = () => {
      if (current !== attempt) return;
      if (!camera.active) {
        stop();
        error.value = "activity.scan.cameraError";
        return;
      }
      if (preview.readyState >= HTMLMediaElement.HAVE_CURRENT_DATA) {
        const value = decode(preview, preview.videoWidth, preview.videoHeight);
        if (value) return accept(value);
      }
      timeout = window.setTimeout(readFrame, 180);
    };
    readFrame();
  } catch (cause) {
    if (current !== attempt) return;
    stop();
    error.value =
      cause instanceof DOMException && cause.name === "NotAllowedError"
        ? "activity.scan.denied"
        : "activity.scan.cameraError";
  }
}

async function readFile(event: Event) {
  const input = event.currentTarget as HTMLInputElement;
  const file = input.files?.[0];
  if (!file) return;
  input.value = "";
  error.value = undefined;
  mode.value = "image";
  const current = ++attempt;
  let bitmap: ImageBitmap | undefined;
  try {
    bitmap = await createImageBitmap(file);
    const decode = await decoder();
    if (current !== attempt) return;
    accept(decode(bitmap, bitmap.width, bitmap.height) ?? "");
  } catch {
    if (current !== attempt) return;
    stop();
    error.value = "activity.scan.imageError";
  } finally {
    bitmap?.close();
  }
}

function onVisibility() {
  if (document.hidden && mode.value === "camera") stop();
}
onMounted(() => document.addEventListener("visibilitychange", onVisibility));
onBeforeUnmount(() => {
  document.removeEventListener("visibilitychange", onVisibility);
  stop();
});
</script>

<template>
  <div class="activity-stack">
    <template v-if="mode === 'camera'">
      <video
        ref="video"
        class="pulse-preview"
        playsinline
        muted
        :aria-label="t('activity.scan.aim')"
      />
      <div class="activity-toolbar">
        <span role="status">{{ t("activity.scan.aim") }}</span>
        <UiButton variant="secondary" @click="stop">{{ t("activity.scan.stop") }}</UiButton>
      </div>
    </template>
    <template v-else>
      <div class="activity-inline-actions">
        <UiButton :disabled="!!mode" data-testid="pulse-camera" @click="start">{{
          t("activity.scan.camera")
        }}</UiButton>
        <UiButton variant="secondary" :loading="mode === 'image'" @click="picker?.click()">{{
          t("activity.scan.image")
        }}</UiButton>
        <input
          ref="picker"
          type="file"
          hidden
          accept="image/*"
          data-testid="pulse-image"
          @change="readFile"
        >
      </div>
      <p class="activity-muted">{{ t("activity.scan.privacy") }}</p>
    </template>
    <UiNotice v-if="error" role="alert" variant="warning">{{ t(error) }}</UiNotice>
  </div>
</template>
