<script setup lang="ts">
import { computed } from "vue";
import PulseProjectionView from "~/components/activity/PulseProjectionView.vue";

definePageMeta({ layout: false });

const route = useRoute();
const { t } = useSiteLocale();
const slug = computed(() => String(route.params.slug ?? ""));

useSeoMeta({
  title: () => `${t("activity.projection.title")} · XCA Portal`,
  robots: "noindex,nofollow",
});
</script>

<template>
  <PulseProjectionView :key="slug" :slug="slug" />
</template>
