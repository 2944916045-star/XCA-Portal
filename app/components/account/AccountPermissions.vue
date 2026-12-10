<script setup lang="ts">
import { UiBadge, UiButton } from "@neoverse-ui/vue";
import { usePermissions } from "~/features/authorization/use-permissions";

const props = defineProps<{ accountId: string }>();
const { t } = useSiteLocale();
const controller = usePermissions(() => props.accountId);
const { state } = controller;
</script>

<template>
  <div data-testid="account-permissions">
    <dt>{{ t("accountPermissions.heading") }}</dt>
    <dd>
      <div role="status" :aria-busy="state.status === 'loading'" :data-state="state.status">
        <template v-if="state.status === 'ready'">
          <ul v-if="state.value.roles.length" class="account-content__permissions">
            <li v-for="entry in state.value.roles" :key="entry.role">
              <UiBadge>
                {{ t(`accountPermissions.${entry.role}`) }} · {{ t("accountPermissions.global") }}
              </UiBadge>
              <span>{{ t(`accountPermissions.${entry.role}Description`) }}</span>
            </li>
          </ul>
          <template v-else>{{ t("accountPermissions.empty") }}</template>
        </template>
        <template v-else-if="state.status === 'loading'">{{
          t("accountPermissions.loading")
        }}</template>
        <template v-else-if="state.status === 'denied' || state.status === 'unauthenticated'">{{
          t("accountPermissions.denied")
        }}</template>
        <template v-else-if="state.status === 'unavailable'">{{
          t("accountPermissions.unavailable")
        }}</template>
      </div>
      <UiButton
        v-if="state.status === 'unavailable' || state.status === 'unauthenticated'"
        variant="ghost"
        @click="controller.refresh()"
      >
        {{ t("accountCenter.retry") }}
      </UiButton>
    </dd>
  </div>
</template>
