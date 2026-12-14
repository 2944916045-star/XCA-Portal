<script setup lang="ts">
import { UiButton, UiCard, UiField, UiSearchBox, UiSelect, UiTable } from "@neoverse-ui/vue";
import { computed, ref, watch } from "vue";
import { useSiteLocale } from "~/composables/useSiteLocale";
import { useAdmin } from "~/features/admin/context";
import type { RoleSelection } from "~/features/admin/role-change";
import { useRolePage } from "~/features/admin/role-paging";
import { parseRoleCandidates } from "~/features/admin/role-records";
import type { DelegableRole } from "~/features/authorization/assignment-records";
import RoleReadControls from "./RoleReadControls.vue";

const emit = defineEmits<{ select: [target: RoleSelection]; clear: [] }>();
const { t } = useSiteLocale();
const admin = useAdmin();
const draft = ref("");
const search = ref("");
const targetRole = ref<DelegableRole>("membership_admin");
const delegableOptions = computed(() => [
  { value: "membership_admin", label: t("accountPermissions.membership_admin") },
  { value: "activity_admin", label: t("accountPermissions.activity_admin") },
]);
const valid = computed(() => /^[^\p{Cc}]{0,64}$/u.test(draft.value.trim()));
const base = () => {
  if (!admin.can("rbac.assignment.grant")) return;
  const params = new URLSearchParams({ limit: "25" });
  if (targetRole.value !== "membership_admin") params.set("role", targetRole.value);
  if (search.value) params.set("q", search.value);
  return `/api/v1/rbac/candidates?${params}`;
};
const { data, state, page, go, refresh } = useRolePage(base, parseRoleCandidates);
watch(data, () => emit("clear"), { flush: "sync" });
function applySearch() {
  if (!valid.value) return;
  search.value = draft.value.trim();
}
</script>

<template>
  <UiCard class="admin-panel" surface="auto">
    <section aria-labelledby="role-candidates" class="admin-stack">
      <div>
        <h2 id="role-candidates">{{ t("adminRoles.candidates") }}</h2>
        <p>{{ t("adminRoles.candidatesHint") }}</p>
      </div>
      <form class="admin-toolbar" @submit.prevent="applySearch">
        <UiField control-id="role-candidate-target" :label="t('adminRoles.role')">
          <template #default="{ controlAttrs }">
            <UiSelect
              v-bind="controlAttrs"
              id="role-candidate-target"
              :model-value="targetRole"
              :options="delegableOptions"
              @update:model-value="
                targetRole = $event === 'activity_admin' ? 'activity_admin' : 'membership_admin'
              "
            />
          </template>
        </UiField>
        <UiField
          control-id="role-search"
          :label="t('adminRoles.searchLabel')"
          :message="!valid ? t('adminRoles.searchLimit') : undefined"
        >
          <template #default="{ controlAttrs }">
            <UiSearchBox
              v-bind="controlAttrs"
              id="role-search"
              v-model="draft"
              :aria-label="t('adminRoles.searchLabel')"
              :clear-label="t('adminRoles.clearSearch')"
            />
          </template>
        </UiField>
        <UiButton type="submit" variant="secondary" :disabled="!valid">{{
          t("adminRoles.search")
        }}</UiButton>
      </form>
      <UiTable v-if="data?.candidates.length" class="admin-table" aria-labelledby="role-candidates">
        <thead>
          <tr>
            <th scope="col">{{ t("adminRoles.account") }}</th>
            <th scope="col">{{ t("adminRoles.accountId") }}</th>
            <th scope="col">{{ t("adminRoles.action") }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="row in data.candidates" :key="row.user_id">
            <td :data-label="t('adminRoles.account')">
              {{ row.display_name }} · {{ row.login_name }}
            </td>
            <td :data-label="t('adminRoles.accountId')">{{ row.user_id }}</td>
            <td :data-label="t('adminRoles.action')">
              <UiButton
                v-if="row.user_id !== admin.actor.value"
                size="sm"
                variant="secondary"
                @click="
                  emit('select', {
                    action: 'grant',
                    userId: row.user_id,
                    role: targetRole,
                    login: row.login_name,
                    name: row.display_name,
                  })
                "
                >{{
                  t("adminRoles.grant")
                }}</UiButton
              >
            </td>
          </tr>
        </tbody>
      </UiTable>
      <p v-else-if="data" role="status">{{ t("adminRoles.noCandidates") }}</p>
      <RoleReadControls
        :state="state"
        :page="page"
        :has-next="!!data?.next_cursor"
        @refresh="refresh"
        @go="go"
      />
    </section>
  </UiCard>
</template>
