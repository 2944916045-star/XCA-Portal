<script setup lang="ts">
import AccountSkeletonBlocks, { type SkeletonLayout } from "./AccountSkeletonBlocks.vue";

defineProps<{
  loading: boolean;
  label: string;
  variant?: SkeletonLayout;
}>();
</script>

<template>
  <div
    class="account-reveal"
    :aria-busy="loading"
    :role="loading ? 'status' : undefined"
    :aria-label="loading ? label : undefined"
  >
    <!-- Only a skeleton may linger; remove private content immediately on invalidation.
         只保留正在淡出的骨架，身份或权限失效时立即移除私人内容。 -->
    <Transition name="account-swap" type="animation" :css="!loading">
      <div v-if="loading" class="account-reveal__skeleton" aria-hidden="true" inert>
        <slot name="skeleton"><AccountSkeletonBlocks :variant="variant" /></slot>
      </div>
      <div v-else class="account-reveal__content"><slot /></div>
    </Transition>
  </div>
</template>

<style scoped>
.account-reveal,
.account-reveal__skeleton,
.account-reveal__content {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  min-inline-size: 0;
  align-content: start;
  gap: inherit;
}
.account-reveal {
  position: relative;
}
.account-swap-leave-active {
  position: absolute;
  inset: 0;
  overflow: clip;
  pointer-events: none;
}
@media (prefers-reduced-motion: no-preference) {
  .account-swap-enter-active,
  .account-swap-leave-active {
    animation: account-reveal var(--neoverse-motion-duration-standard)
      var(--neoverse-motion-easing-symmetric) both;
  }
  .account-swap-leave-active {
    animation-direction: reverse;
  }
}
@media (prefers-reduced-motion: reduce) {
  .account-swap-leave-active {
    display: none;
  }
}
@keyframes account-reveal {
  from {
    opacity: 0;
  }
  to {
    opacity: 1;
  }
}
</style>
