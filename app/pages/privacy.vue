<script setup lang="ts">
import LegalDocument from "~/components/legal/LegalDocument.vue";
import { useLegalDocument } from "~/composables/useLegalDocument";

const { page, pending, errorText } = await useLegalDocument("privacy");
</script>

<template>
  <LegalDocument :page="page" :pending="pending" :error-text="errorText" />
</template>
