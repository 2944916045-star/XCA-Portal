import { computed, ref, watch } from "vue";
import { useAdminQuery } from "./query";

export function useRolePage<T extends { next_cursor: string | null }>(
  base: () => string | undefined,
  parse: (raw: unknown) => T | undefined,
) {
  const cursors = ref<string[]>([]);
  const page = computed(() => cursors.value.length + 1);
  watch(
    base,
    () => {
      cursors.value = [];
    },
    { flush: "sync" },
  );
  const query = useAdminQuery(() => {
    const url = base();
    const cursor = cursors.value.at(-1);
    return url && cursor ? `${url}&cursor=${encodeURIComponent(cursor)}` : url;
  }, parse);
  function go(requested: number) {
    if (requested === page.value + 1) {
      const cursor = query.data.value?.next_cursor;
      if (cursor && !cursors.value.includes(cursor)) cursors.value.push(cursor);
    } else if (requested >= 1 && requested < page.value) {
      cursors.value.splice(requested - 1);
    }
  }
  return { ...query, page, go };
}
