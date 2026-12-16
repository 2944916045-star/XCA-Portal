<script setup lang="ts">
import { UiAction, UiButton, UiNotice } from "@neoverse-ui/vue";
import { computed, watch } from "vue";
import { NuxtLink } from "#components";
import AccountReveal from "~/components/account/AccountReveal.vue";
import { TERMINAL_LOGIN_LINK } from "~/config/site";
import type { AccountController } from "~/features/account/use-account";
import { provideAdmin } from "~/features/admin/context";
import { allowsModule, moduleAt } from "~/features/admin/modules";
import type { PermissionController } from "~/features/authorization/controller";
import "~/components/admin/admin.css";

definePageMeta({ path: "/admin" });

const props = defineProps<{ account: AccountController; permissions: PermissionController }>();
const { status, info, retry } = props.account;
const actor = computed(() => (status.value === "ready" ? (info.value?.account.id ?? "") : ""));
const ctx = provideAdmin(actor, props.permissions);
const { live, notice } = ctx;
const { state } = props.permissions;
const { t } = useSiteLocale();
// The gate must use the destination before Nuxt publishes the rendered page route.
// 门禁决定是否渲染页面，不能等待页面渲染之后才发布的路由。
const { currentRoute } = useRouter();
const selected = computed(() => moduleAt(currentRoute.value.path));
const ready = computed(() => live.value && allowsModule(selected.value, ctx.can));
const busy = computed(() => status.value === "checking" || state.value.status === "loading");
const denied = computed(
  () => state.value.status === "denied" || (state.value.status === "ready" && !ready.value),
);
watch(
  () => currentRoute.value.path,
  () => {
    notice.value = undefined;
  },
);
</script>

<template>
  <div class="admin-stack">
    <AccountReveal
      :loading="busy"
      :label="t('admin.checking')"
      :variant="selected === 'overview' ? 'cards' : 'table'"
    >
      <div v-if="status === 'guest'" class="admin-stack">
        <p>{{ t("admin.signin") }}</p>
        <UiAction :as="NuxtLink" :to="TERMINAL_LOGIN_LINK">{{ t("account.signin") }}</UiAction>
      </div>
      <UiNotice v-else-if="denied" variant="warning" role="status">{{
        t("admin.denied")
      }}</UiNotice>
      <template v-else-if="ready">
        <UiNotice v-if="notice" role="status">{{ t(notice) }}</UiNotice>
        <div :key="actor" class="admin-stack"><NuxtPage /></div>
      </template>
      <div v-else class="admin-stack">
        <p role="status">{{ t("admin.unavailable") }}</p>
        <UiButton variant="secondary" @click="actor ? ctx.refresh() : retry()">
          {{ t("accountCenter.retry") }}
        </UiButton>
      </div>
    </AccountReveal>
  </div>
</template>
