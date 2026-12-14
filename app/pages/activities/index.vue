<script setup lang="ts">
import ActivityCenterView from "~/components/activity/ActivityCenterView.vue";

const { t } = useSiteLocale();
useSeoMeta({
  title: () => `${t("activity.centerTitle")} · XCA Portal`,
  description: () => t("activity.centerSubtitle"),
});
</script>

<template>
  <ActivityCenterView />
</template>
