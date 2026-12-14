import type { LegalDocument, LegalDocumentKind } from "#shared/types/portal-documents";

/**
 * Load one legal document for the current site language and keep SEO in sync.
 * 按当前站点语言加载一份法律文本，并同步 SEO 信息。
 */
export async function useLegalDocument(kind: LegalDocumentKind) {
  const { locale } = useSiteLocale();
  // One query holds both languages, so switching language swaps the text in place.
  // 一次查询同时取回两种语言，语言切换就地替换正文。
  const asyncData = useFetch(`/api/documents/${kind}` as const, {
    lazy: true,
    getCachedData: (key, nuxtApp) => nuxtApp.payload.data[key] ?? nuxtApp.static.data[key],
  });
  const page = computed(
    () =>
      asyncData.data.value?.find(
        (entry): entry is LegalDocument => entry.document === kind && entry.locale === locale.value,
      ) ?? null,
  );

  // A failed content query keeps the site shell; only the legal body is replaced.
  // 内容查询失败时保留站点外壳，只替换法律正文。
  const errorText = computed(() => {
    const value = asyncData.error.value as
      | { statusCode?: number; statusMessage?: string; message?: string }
      | null
      | undefined;
    if (!value) return "";
    return [value.statusCode, value.statusMessage ?? value.message].filter(Boolean).join(" ");
  });

  // Missing content only counts once the query settled, so loading never 404s.
  // 仅在查询结束后判定正文缺失，加载中不会返回 404。
  watchEffect(() => {
    if (asyncData.status.value === "success" && !page.value) {
      showError(createError({ statusCode: 404, statusMessage: "Legal content not found" }));
    }
  });

  useSeoMeta({
    title: () => page.value?.title,
    description: () => page.value?.description,
    ogTitle: () => page.value?.title,
    ogDescription: () => page.value?.description,
  });

  // Await only after every Nuxt composable above has run inside the setup context.
  // 只在上述 Nuxt 可组合项都在 setup 上下文执行后等待查询。
  await asyncData;

  return {
    page,
    pending: computed(() => asyncData.status.value !== "success" && !page.value),
    errorText,
  };
}
