<script setup lang="ts">
import { UiButton, UiCard, UiDialog, UiNotice, UiSkeleton, UiTag } from "@neoverse-ui/vue";
import { computed, type Ref, watch } from "vue";
import { useApplications } from "~/features/account/use-applications";
import AccountReveal from "./AccountReveal.vue";
import AccountSkeletonBlocks from "./AccountSkeletonBlocks.vue";

const props = defineProps<{ userId: string; writesReady: Ref<boolean | undefined> }>();
const emit = defineEmits<{ busy: [value: boolean] }>();
const { locale, t } = useSiteLocale();
const dates = computed(
  () => new Intl.DateTimeFormat(locale.value, { dateStyle: "medium", timeStyle: "short" }),
);
const { state, target, notice, revoking, writesReady, refresh, select, confirm } = useApplications(
  () => props.userId,
  props.writesReady,
);
watch(revoking, (busy) => emit("busy", busy), { flush: "sync" });
</script>

<template>
  <div class="account-content" data-testid="account-applications" :data-state="state.status">
    <div class="account-actions account-apps__toolbar">
      <p class="account-panel__hint">{{ t("accountApps.hint") }}</p>
      <UiButton
        variant="secondary"
        data-testid="oidc-refresh"
        :disabled="revoking || state.status === 'loading'"
        @click="refresh"
      >
        {{ t(state.status === "unavailable" ? "accountCenter.retry" : "accountApps.refresh") }}
      </UiButton>
    </div>
    <UiNotice v-if="writesReady === false" variant="warning" role="status">
      {{ t("accountApps.readOnly") }}
    </UiNotice>
    <UiNotice v-if="notice" :variant="notice === 'revoked' ? 'success' : 'warning'" role="status">
      {{ t(`accountApps.${notice}`) }}
    </UiNotice>
    <AccountReveal :loading="state.status === 'loading'" :label="t('accountApps.loading')">
      <template #skeleton>
        <UiCard class="account-panel" surface="auto">
          <UiSkeleton variant="title" width="min(12rem, 46%)" />
          <AccountSkeletonBlocks variant="details" />
        </UiCard>
      </template>
      <UiNotice v-if="state.status === 'disabled'" variant="info" role="status">
        {{ t("accountApps.disabled") }}
      </UiNotice>
      <UiNotice v-else-if="state.status !== 'ready'" variant="warning" role="status">
        {{ t("accountApps.unavailable") }}
      </UiNotice>
      <UiNotice
        v-else-if="!state.items.length"
        variant="info"
        role="status"
        data-testid="oidc-applications-empty"
      >
        {{ t("accountApps.empty") }}
      </UiNotice>
      <template v-else>
        <UiCard
          v-for="(app, index) in state.items"
          :key="app.client_id"
          as="section"
          surface="auto"
          class="account-panel account-app"
          data-testid="oidc-application"
          :aria-labelledby="`account-app-${index}`"
        >
          <div class="account-actions account-app__header">
            <h2 :id="`account-app-${index}`" class="account-panel__title">
              <bdi>{{ app.name }}</bdi>
            </h2>
            <UiButton
              variant="secondary"
              size="sm"
              data-testid="oidc-revoke"
              :aria-describedby="`account-app-${index}`"
              :disabled="!writesReady || revoking"
              @click="select(app)"
            >
              {{ t("accountApps.revoke") }}
            </UiButton>
          </div>
          <p v-if="app.description" class="account-panel__hint" dir="auto">{{ app.description }}</p>
          <dl class="account-facts">
            <div>
              <dt>{{ t("accountApps.clientId") }}</dt>
              <dd><code>{{ app.client_id }}</code></dd>
            </div>
            <div>
              <dt>{{ t("accountApps.grantedAt") }}</dt>
              <dd>
                <time :datetime="app.granted_at">{{ dates.format(new Date(app.granted_at)) }}</time>
              </dd>
            </div>
            <div>
              <dt>{{ t("accountApps.sessions") }}</dt>
              <dd data-testid="oidc-sessions">{{ app.sessions }}</dd>
            </div>
          </dl>
          <h3 class="account-panel__subtitle">{{ t("accountApps.scopes") }}</h3>
          <ul class="account-app__scopes" data-testid="oidc-scopes">
            <li v-for="scope in app.scopes" :key="scope">
              <UiTag variant="info" size="sm"><code>{{ scope }}</code></UiTag>
              <span>{{ t(`oidc.scope.${scope}`) }}</span>
            </li>
          </ul>
        </UiCard>
      </template>
    </AccountReveal>
    <UiDialog
      :open="!!target"
      :title="t('accountApps.confirmTitle')"
      :description="t('accountApps.confirmBody')"
      role="alertdialog"
      @update:open="!$event && (target = undefined)"
    >
      <p v-if="target" class="account-app__target">
        <bdi>{{ target.name }}</bdi> · <code>{{ target.client_id }}</code>
      </p>
      <template #footer>
        <UiButton variant="secondary" @click="target = undefined">{{
          t("interaction.cancel")
        }}</UiButton>
        <UiButton
          variant="danger"
          data-testid="oidc-confirm-revoke"
          :disabled="!target || !writesReady || revoking"
          @click="confirm"
        >
          {{ t("accountApps.confirm") }}
        </UiButton>
      </template>
    </UiDialog>
  </div>
</template>

<style scoped>
.account-apps__toolbar > p {
  flex: 1 1 24rem;
}
.account-app,
.account-app__target {
  overflow-wrap: anywhere;
}
.account-app__header {
  justify-content: space-between;
}
.account-app__scopes {
  display: grid;
  gap: var(--neoverse-space-2);
  margin: 0;
  padding: 0;
  list-style: none;
}
.account-app__scopes li {
  display: grid;
  grid-template-columns: max-content minmax(0, 1fr);
  align-items: center;
  gap: var(--neoverse-space-3);
}
</style>
