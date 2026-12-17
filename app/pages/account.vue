<script setup lang="ts">
import { computed } from "vue";
import AccountShell from "~/components/account/AccountShell.vue";
import { PROFILE_SETUP_ROUTE } from "~/config/site";
import { accountSection } from "~/features/account/sections";
import { useAccount } from "~/features/account/use-account";
import { moduleAt } from "~/features/admin/modules";
import type { Permission } from "~/features/authorization/client";
import { usePermissions } from "~/features/authorization/use-permissions";

definePageMeta({
  middleware(to, from) {
    if (to.matched[0] === from.matched[0]) to.meta.viewTransition = false;
  },
});

const { t } = useSiteLocale();
const { currentRoute } = useRouter();
const selected = computed(() => moduleAt(currentRoute.value.path));
const setup = computed(() => currentRoute.value.matched.at(-1)?.path === PROFILE_SETUP_ROUTE);
const account = useAccount();
const { status, info } = account;
const identity = computed(() =>
  status.value === "ready" && info.value
    ? {
        label: info.value.profile.real_name || info.value.profile.login_name,
        user: info.value.profile.login_name,
      }
    : undefined,
);
const section = computed(() =>
  !selected.value && (identity.value || status.value === "checking")
    ? accountSection(currentRoute.value.query.section)
    : undefined,
);
const permissions = usePermissions(() =>
  !setup.value && status.value === "ready" ? (info.value?.account.id ?? "") : "",
);
guardActivityCreation(permissions);
const can = (permission: Permission) => permissions.can(permission, { type: "global" });
useSeoMeta({
  title: () =>
    selected.value
      ? `${t(`admin.${selected.value}`)} · ${t("admin.title")}`
      : t(setup.value ? "accountCenter.setupTitle" : "accountCenter.heading"),
  robots: "noindex,nofollow",
});
</script>

<template>
  <NuxtPage v-if="setup" :account="account" />
  <AccountShell
    v-else
    data-testid="account-center"
    :data-status="status"
    :checking="status === 'checking'"
    :section="section"
    :module="selected"
    :identity="identity"
    :can="can"
  >
    <NuxtPage :account="account" :permissions="permissions" />
  </AccountShell>
</template>
