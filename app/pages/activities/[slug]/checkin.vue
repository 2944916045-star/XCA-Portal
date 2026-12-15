<script setup lang="ts">
import { computed } from "vue";
import PulseCheckInView from "~/components/activity/PulseCheckInView.vue";

const route = useRoute();
const { t } = useSiteLocale();
const slug = computed(() => String(route.params.slug ?? ""));
const checkpoint = computed(() =>
  typeof route.query.checkpoint === "string" ? route.query.checkpoint : undefined,
);

useSeoMeta({
  title: () => `${t("activity.pulse.title")} · XCA Portal`,
  robots: "noindex,nofollow",
});
</script>

<template>
  <PulseCheckInView :key="`${slug}/${checkpoint ?? ''}`" :slug="slug" :checkpoint="checkpoint" />
</template>
