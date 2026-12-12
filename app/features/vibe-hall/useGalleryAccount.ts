import { onMounted, ref, shallowRef } from "vue";
import { type GalleryMine, galleryMine } from "./gallery";

export function useGalleryAccount(localReview: boolean) {
  const mine = shallowRef<GalleryMine>();
  const state = ref<"loading" | "guest" | "ready" | "error">("loading");
  let revision = 0;
  async function refresh() {
    const attempt = ++revision;
    if (!mine.value) state.value = "loading";
    try {
      const result = await galleryMine();
      if (attempt !== revision) return;
      mine.value = result;
      state.value = "ready";
    } catch (error) {
      if (attempt !== revision) return;
      mine.value = undefined;
      state.value =
        error instanceof Error && "statusCode" in error && error.statusCode === 401
          ? "guest"
          : "error";
    }
  }
  if (!localReview) onMounted(refresh);
  return { mine, state, refresh };
}
