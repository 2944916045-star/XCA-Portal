<script setup lang="ts">
import { computed } from "vue";
import ActivityDetailView from "~/components/activity/ActivityDetailView.vue";

const route = useRoute();
const { t } = useSiteLocale();
const slug = computed(() => String(route.params.slug ?? ""));

useSeoMeta({
  title: () => `${t("activity.centerTitle")} · XCA Portal`,
});
</script>

<template>
  <ActivityDetailView :key="slug" :slug="slug" />
</template>
