<script setup lang="ts">
import { UiCard, UiSkeleton } from "@neoverse-ui/vue";
import type { AccountSection } from "~/features/account/sections";
import AccountSkeletonBlocks from "./AccountSkeletonBlocks.vue";

defineProps<{ section: AccountSection; setup?: boolean }>();
</script>

<template>
  <template v-if="section === 'overview'">
    <UiCard surface="auto" class="account-identity">
      <UiSkeleton
        variant="avatar"
        width="calc(var(--neoverse-avatar-size-lg) + var(--neoverse-space-2))"
      />
      <div class="account-identity__body">
        <div class="account-actions">
          <UiSkeleton variant="title" width="min(9rem, 80%)" height="1.2lh" />
          <UiSkeleton variant="rect" width="5.25rem" height="var(--neoverse-space-7)" />
        </div>
        <UiSkeleton width="min(9rem, 64%)" :lines="1" />
        <UiSkeleton width="min(18rem, 92%)" :lines="1" />
      </div>
      <UiSkeleton
        class="placeholder-edit"
        variant="rect"
        width="5rem"
        height="var(--neoverse-button-height-md)"
      />
    </UiCard>
    <div class="account-overview">
      <UiCard v-for="panel in 2" :key="panel" class="account-panel" surface="auto">
        <UiSkeleton variant="title" width="35%" />
        <AccountSkeletonBlocks variant="details" />
      </UiCard>
      <UiCard class="account-panel account-panel--wide" surface="auto">
        <UiSkeleton variant="title" width="min(9rem, 40%)" />
        <div class="account-facts">
          <div v-for="item in 2" :key="item"><UiSkeleton width="70%" :lines="2" /></div>
        </div>
      </UiCard>
    </div>
  </template>
  <UiCard v-else-if="section === 'profile'" surface="auto" class="account-panel">
    <div class="account-profile__form">
      <div v-for="row in 3" :key="row" class="account-profile__pair">
        <div v-for="field in 2" :key="field" class="account-profile__fields">
          <UiSkeleton width="25%" :lines="1" />
          <UiSkeleton variant="rect" height="var(--neoverse-button-height-md)" />
        </div>
      </div>
      <div v-if="!setup" class="account-profile__avatar">
        <UiSkeleton variant="avatar" width="var(--neoverse-avatar-size-lg)" />
        <UiSkeleton v-for="item in 5" :key="item" width="58%" :lines="1" />
      </div>
      <div v-if="!setup" class="account-profile__fields">
        <UiSkeleton width="20%" :lines="1" />
        <UiSkeleton variant="rect" height="5lh" />
      </div>
      <UiSkeleton
        class="account-profile__actions"
        variant="rect"
        width="40%"
        height="var(--neoverse-button-height-md)"
      />
    </div>
  </UiCard>
  <template v-else-if="section === 'activities'">
    <div class="account-actions placeholder-toolbar">
      <UiSkeleton width="min(100%, 21rem)" :lines="2" />
      <UiSkeleton variant="rect" width="7rem" height="var(--neoverse-button-height-md)" />
    </div>
    <AccountSkeletonBlocks variant="cards" />
  </template>
  <template v-else>
    <UiSkeleton v-if="section === 'applications'" width="60%" :lines="1" />
    <UiCard v-if="section === 'security'" surface="auto" class="account-panel">
      <UiSkeleton variant="title" width="24%" />
      <UiSkeleton width="40%" :lines="1" />
    </UiCard>
    <UiCard surface="auto" class="account-panel">
      <UiSkeleton variant="title" width="min(12rem, 46%)" />
      <AccountSkeletonBlocks variant="details" />
      <template v-if="section === 'security'">
        <UiSkeleton variant="title" width="26%" />
        <UiSkeleton variant="rect" height="4lh" />
      </template>
    </UiCard>
  </template>
</template>

<style scoped>
.placeholder-edit {
  align-self: start;
}
.placeholder-toolbar {
  justify-content: space-between;
}
@media (max-width: 38rem) {
  .placeholder-edit {
    display: none;
  }
}
</style>
