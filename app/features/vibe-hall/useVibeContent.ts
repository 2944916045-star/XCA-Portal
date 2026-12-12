export function useVibeContent() {
  return useFetch("/api/documents/vibe", {
    lazy: true,
    getCachedData: (key, nuxtApp) => nuxtApp.payload.data[key] ?? nuxtApp.static.data[key],
  });
}

export function useVibeLocalReview() {
  const option = useRuntimeConfig().public.vibeLocalReview;
  return String(option) === "true";
}
