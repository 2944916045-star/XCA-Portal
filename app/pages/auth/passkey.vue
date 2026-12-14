<script setup lang="ts">
import AuthPanel from "~/components/auth/AuthPanel.vue";

const { data: capabilities, error } = await useFetch("/api/passkey-qa");
if (error.value) {
  const hidden = error.value.statusCode === 404;
  throw createError({
    statusCode: hidden ? 404 : 503,
    statusMessage: hidden ? "Not Found" : "Passkey availability unavailable",
  });
}
</script>

<template>
  <AuthPanel :capabilities="capabilities ?? undefined" qa />
</template>
