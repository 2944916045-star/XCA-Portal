<script setup lang="ts">
import { useId } from "vue";

const gradient = useId();
</script>

<template>
  <svg viewBox="0 0 500 180" fill="none" preserveAspectRatio="none" aria-hidden="true">
    <defs>
      <linearGradient :id="gradient">
        <stop stop-color="var(--neoverse-color-accent-primary)" stop-opacity="0" />
        <stop offset=".45" stop-color="var(--neoverse-color-accent-primary)" />
        <stop offset="1" stop-color="var(--neoverse-color-accent-secondary)" />
      </linearGradient>
    </defs>
    <g :stroke="`url(#${gradient})`">
      <path
        v-for="i in 24"
        :key="i"
        :d="`M0 ${110 + i * 3} C140 ${210 - i * 3} 165 ${25 + i * 5} 285 ${83 + i * 3} S415 ${215 - i * 7} 520 ${4 + i * 3}`"
      />
    </g>
  </svg>
</template>
