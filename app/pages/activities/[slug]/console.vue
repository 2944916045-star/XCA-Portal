<script setup lang="ts">
import { computed } from "vue";
import PulseConsoleView from "~/components/activity/PulseConsoleView.vue";

const route = useRoute();
const { t } = useSiteLocale();
const slug = computed(() => String(route.params.slug ?? ""));

useSeoMeta({
  title: () => `${t("activity.console.title")} · XCA Portal`,
  robots: "noindex,nofollow",
});
</script>

<template>
  <PulseConsoleView :key="slug" :slug="slug" />
</template>
