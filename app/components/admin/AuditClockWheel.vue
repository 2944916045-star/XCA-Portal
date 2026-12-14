<script setup lang="ts">
import { UiButton } from "@neoverse-ui/vue";
import { useId, useTemplateRef, watch } from "vue";

const props = defineProps<{ label: string; count: number }>();
const selected = defineModel<number>({ required: true });
const emit = defineEmits<{ confirm: [] }>();
const id = useId();
const wheel = useTemplateRef<HTMLElement>("wheel");
let step = 0;

function clamp(index: number) {
  return Math.max(0, Math.min(index, props.count - 1));
}

function choose(index: number) {
  const list = wheel.value;
  if (!list) return;
  const next = clamp(index);
  selected.value = next;
  list.focus({ preventScroll: true });
  list.scrollTop = next * step;
}

function scroll() {
  if (step && wheel.value) selected.value = clamp(Math.round(wheel.value.scrollTop / step));
}

watch(wheel, (list, _, onCleanup) => {
  if (!list) return;
  // The popover is hidden at mount. Measure the distance between snap points once visible.
  // 浮层挂载时尚不可见，显示后再按实际滚动范围计算相邻刻度间距。
  const observer = new ResizeObserver(() => {
    step = (list.scrollHeight - list.clientHeight) / (props.count - 1);
    list.scrollTop = selected.value * step;
  });
  observer.observe(list);
  onCleanup(() => observer.disconnect());
});
</script>

<template>
  <div
    ref="wheel"
    class="clock-wheel"
    role="listbox"
    tabindex="0"
    :aria-label="label"
    :aria-activedescendant="`${id}-${selected}`"
    @scroll="scroll"
    @keydown.up.prevent="choose(selected - 1)"
    @keydown.down.prevent="choose(selected + 1)"
    @keydown.home.prevent="choose(0)"
    @keydown.end.prevent="choose(count - 1)"
    @keydown.enter.prevent="emit('confirm')"
  >
    <UiButton
      v-for="n in count"
      :id="`${id}-${n - 1}`"
      :key="n"
      class="clock-option"
      type="button"
      variant="ghost"
      role="option"
      tabindex="-1"
      :aria-selected="selected === n - 1"
      @click="choose(n - 1)"
    >
      {{ String(n - 1).padStart(2, "0") }}
    </UiButton>
  </div>
</template>

<style scoped>
.clock-wheel {
  --peers: 2;
  display: grid;
  grid-auto-rows: var(--neoverse-button-height-md);
  block-size: calc((2 * var(--peers) + 1) * var(--neoverse-button-height-md));
  padding-block: calc(var(--peers) * var(--neoverse-button-height-md));
  overflow-y: auto;
  overscroll-behavior: contain;
  touch-action: pan-y pinch-zoom;
  scrollbar-width: none;
  scroll-snap-type: y mandatory;
  border-radius: var(--neoverse-radius-control);
}
.clock-wheel::-webkit-scrollbar {
  display: none;
}
.clock-option {
  scroll-snap-align: center;
  font-variant-numeric: tabular-nums;
  font-size: var(--neoverse-font-size-md);
  color: var(--neoverse-color-text-secondary);
}
.clock-option[aria-selected="true"] {
  font-weight: var(--neoverse-font-weight-semibold);
  color: var(--neoverse-color-text-primary);
}
@media (max-height: 30rem) {
  .clock-wheel {
    --peers: 1;
  }
}
</style>
