import {
  type ComputedRef,
  computed,
  type InjectionKey,
  inject,
  onBeforeUnmount,
  onMounted,
  provide,
  type Ref,
  ref,
  shallowRef,
} from "vue";
import { useSiteLocale } from "~/composables/useSiteLocale";
import { listActivityCategories } from "./api";
import type { ActivityCategory, ActivityCategoryPreset } from "./types";

interface CategoryDirectory {
  presets: Ref<ActivityCategoryPreset[]>;
  options: ComputedRef<{ value: ActivityCategory; label: string; keywords: string[] }[]>;
  categoryNames(codes: ActivityCategory[]): string;
  loading: Ref<boolean>;
  unavailable: Ref<boolean>;
  reload(): Promise<void>;
  applyPreset(saved: ActivityCategoryPreset): void;
}

const directory: InjectionKey<CategoryDirectory> = Symbol("activity-categories");

export function useActivityCategories(): CategoryDirectory {
  const parent = inject(directory, null);
  if (parent) return parent;

  const { locale } = useSiteLocale();
  const presets = shallowRef<ActivityCategoryPreset[]>([]);
  const loading = ref(true);
  const unavailable = ref(false);
  const lifetime = new AbortController();

  async function reload() {
    loading.value = true;
    unavailable.value = false;
    const result = await listActivityCategories(lifetime.signal);
    if (lifetime.signal.aborted) return;
    loading.value = false;
    unavailable.value = !result.ok;
    if (result.ok) presets.value = result.data.categories;
  }
  onMounted(reload);
  onBeforeUnmount(() => lifetime.abort());

  const options = computed(() =>
    presets.value.map(({ code, name_zh, name_en }) => ({
      value: code,
      label: locale.value === "en" ? name_en : name_zh,
      keywords: [name_zh, name_en],
    })),
  );
  const labels = computed(() => new Map(options.value.map(({ value, label }) => [value, label])));

  function categoryNames(codes: ActivityCategory[]) {
    if (loading.value) return "";
    return codes.map((code) => labels.value.get(code) ?? code).join(" · ");
  }

  function applyPreset(saved: ActivityCategoryPreset) {
    const items = presets.value;
    const index = items.findIndex(({ code }) => code === saved.code);
    presets.value = index < 0 ? [...items, saved] : items.with(index, saved);
  }

  const current = { presets, options, categoryNames, loading, unavailable, reload, applyPreset };
  provide(directory, current);
  return current;
}
