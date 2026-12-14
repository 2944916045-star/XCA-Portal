<script setup lang="ts">
import AccountCenter from "~/components/account/AccountCenter.vue";

const { t } = useSiteLocale();
useSeoMeta({ title: () => t("accountCenter.heading"), robots: "noindex,nofollow" });
</script>

<template>
  <AccountCenter />
</template>
