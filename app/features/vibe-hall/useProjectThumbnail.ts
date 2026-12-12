import { onScopeDispose, ref, shallowRef } from "vue";

const formats = ["image/png", "image/jpeg", "image/webp", "image/avif"];
const maxMiB = 5;
const maxBytes = maxMiB * 1024 * 1024;

export function useProjectThumbnail() {
  const image = shallowRef<{ file: File; url: string }>();
  const pending = ref(false);
  const error = ref<"vibe.thumbnailType" | "vibe.thumbnailSize" | "vibe.thumbnailRead">();
  let revision = 0;

  function clear() {
    revision += 1;
    if (image.value) URL.revokeObjectURL(image.value.url);
    image.value = undefined;
    pending.value = false;
    error.value = undefined;
  }

  async function select(event: Event) {
    if (!(event.target instanceof HTMLInputElement)) return;
    const input = event.target;
    const file = input.files?.[0];
    if (!file) return;
    input.value = "";
    const attempt = ++revision;
    error.value = undefined;
    pending.value = false;
    if (!formats.includes(file.type)) {
      error.value = "vibe.thumbnailType";
      return;
    }
    if (file.size > maxBytes) {
      error.value = "vibe.thumbnailSize";
      return;
    }
    const url = URL.createObjectURL(file);
    pending.value = true;
    try {
      const test = new Image();
      test.src = url;
      await test.decode();
      if (attempt !== revision) return;
      if (image.value) URL.revokeObjectURL(image.value.url);
      image.value = { file, url };
    } catch {
      if (attempt === revision) error.value = "vibe.thumbnailRead";
    } finally {
      if (image.value?.url !== url) URL.revokeObjectURL(url);
      if (attempt === revision) pending.value = false;
    }
  }

  onScopeDispose(clear);
  return { image, pending, error, select, clear, accept: formats.join(","), maxMiB };
}
