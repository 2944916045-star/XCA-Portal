<script setup lang="ts">
import { UiAvatar } from "@neoverse-ui/vue";
import type { AvatarStyle } from "~/features/account/profile";

defineProps<{ name: string; styleKey: AvatarStyle }>();
</script>

<template>
  <span class="account-avatar" :data-avatar-style="styleKey">
    <UiAvatar :name="name" shape="circle" size="lg" />
  </span>
</template>
