<script setup lang="ts">
import { UiButton, UiCard, UiField, UiSearchBox, UiSelect, UiTable } from "@neoverse-ui/vue";
import { computed, ref, shallowRef, watch } from "vue";
import MemberReadState from "~/components/admin/MemberReadState.vue";
import { useSiteLocale } from "~/composables/useSiteLocale";
import { useAdmin } from "~/features/admin/context";
import {
  accountStatuses,
  departments,
  memberPage,
  membersPath,
  statuses,
} from "~/features/admin/member-records";
import { useAdminQuery } from "~/features/admin/query";

const { t } = useSiteLocale();
const admin = useAdmin();
const q = ref("");
const status = ref<string | number>("");
const department = ref<string | number>("");
const accountStatus = ref<string | number>("");
const limit = ref<string | number>(25);
const choices = computed(() => {
  const all = { value: "", label: t("adminMembers.all") };
  return {
    status: [
      all,
      ...(["none", ...statuses] as const).map((value) => ({
        value,
        label: t(`adminMembers.status.${value}`),
      })),
    ],
    department: [
      all,
      ...departments.map((value) => ({ value, label: t(`adminMembers.department.${value}`) })),
    ],
    account: [
      all,
      ...accountStatuses.map((value) => ({ value, label: t(`adminMembers.account.${value}`) })),
    ],
  };
});
const pageSizes = [10, 25, 50].map((value) => ({ value, label: String(value) }));
const selection = shallowRef({ params: "limit=25", cursors: [] as string[] });
const queryValid = computed(() => /^[^\p{Cc}]{0,64}$/u.test(q.value.trim()));
function apply() {
  if (!queryValid.value) return;
  const params = new URLSearchParams({ limit: String(limit.value) });
  if (q.value.trim()) params.set("q", q.value.trim());
  if (status.value) params.set("status", String(status.value));
  if (department.value) params.set("department", String(department.value));
  if (accountStatus.value) params.set("account_status", String(accountStatus.value));
  selection.value = { params: params.toString(), cursors: [] };
}
function reset() {
  q.value = "";
  status.value = "";
  department.value = "";
  accountStatus.value = "";
  limit.value = 25;
  apply();
}
watch(admin.actor, reset, { flush: "sync" });
const { data, state, refresh } = useAdminQuery(() => {
  if (!admin.can("membership.read")) return;
  const { params, cursors } = selection.value;
  const cursor = cursors.at(-1);
  return `${membersPath}?${params}${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ""}`;
}, memberPage);
function page(next: boolean) {
  const { params, cursors } = selection.value;
  const cursor = data.value?.next_cursor;
  if (next && cursor && !cursors.includes(cursor))
    selection.value = { params, cursors: [...cursors, cursor] };
  if (!next && cursors.length) selection.value = { params, cursors: cursors.slice(0, -1) };
}
</script>

<template>
  <section class="admin-stack" data-testid="admin-members">
    <header>
      <h2>{{ t("adminMembers.directory") }}</h2>
      <p>{{ t("adminMembers.directoryHint") }}</p>
    </header>
    <UiCard as="section" surface="auto" class="admin-panel">
      <form class="admin-stack" @submit.prevent="apply">
        <div class="admin-toolbar">
          <UiField
            v-slot="{ controlAttrs }"
            control-id="member-search"
            :label="t('adminMembers.search')"
            :message="queryValid ? undefined : t('adminMembers.searchInvalid')"
            :validation="queryValid ? 'none' : 'error'"
          >
            <UiSearchBox
              v-bind="controlAttrs"
              v-model="q"
              autocomplete="off"
              :clear-label="t('adminMembers.clearSearch')"
              :validation="queryValid ? 'none' : 'error'"
            />
          </UiField>
          <UiField
            v-slot="{ controlAttrs }"
            control-id="member-status-filter"
            :label="t('adminMembers.membershipStatus')"
          >
            <UiSelect
              v-bind="controlAttrs"
              v-model="status"
              :aria-label="t('adminMembers.membershipStatus')"
              :options="choices.status"
            />
          </UiField>
          <UiField
            v-slot="{ controlAttrs }"
            control-id="member-department-filter"
            :label="t('adminMembers.departmentFilter')"
          >
            <UiSelect
              v-bind="controlAttrs"
              v-model="department"
              :aria-label="t('adminMembers.departmentFilter')"
              :options="choices.department"
            />
          </UiField>
          <UiField
            v-slot="{ controlAttrs }"
            control-id="member-account-filter"
            :label="t('adminMembers.accountStatus')"
          >
            <UiSelect
              v-bind="controlAttrs"
              v-model="accountStatus"
              :aria-label="t('adminMembers.accountStatus')"
              :options="choices.account"
            />
          </UiField>
          <UiField
            v-slot="{ controlAttrs }"
            control-id="member-limit"
            :label="t('adminMembers.pageSize')"
          >
            <UiSelect
              v-bind="controlAttrs"
              v-model="limit"
              :aria-label="t('adminMembers.pageSize')"
              :options="pageSizes"
            />
          </UiField>
        </div>
        <div class="admin-actions">
          <UiButton type="submit" :disabled="!queryValid">{{
            t("adminMembers.applyFilters")
          }}</UiButton>
          <UiButton type="button" variant="secondary" @click="reset">{{
            t("adminMembers.resetFilters")
          }}</UiButton>
        </div>
      </form>
    </UiCard>
    <UiCard as="section" surface="auto" class="admin-panel admin-stack">
      <h2>{{ t("adminMembers.results") }}</h2>
      <MemberReadState :state="state" variant="table" @refresh="refresh">
        <template v-if="data">
          <UiTable
            v-if="data.members.length"
            class="admin-table"
            :aria-label="t('adminMembers.results')"
          >
            <thead>
              <tr>
                <th scope="col">{{ t("adminMembers.displayName") }}</th>
                <th scope="col">{{ t("adminMembers.login") }}</th>
                <th scope="col">{{ t("adminMembers.accountStatus") }}</th>
                <th scope="col">{{ t("adminMembers.membershipStatus") }}</th>
                <th scope="col">{{ t("adminMembers.departments") }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="member in data.members" :key="member.user_id">
                <td :data-label="t('adminMembers.displayName')">
                  <NuxtLink :to="`/admin/members/${member.user_id}`" no-prefetch>{{
                    member.display_name
                  }}</NuxtLink>
                </td>
                <td :data-label="t('adminMembers.login')">{{ member.login_name }}</td>
                <td :data-label="t('adminMembers.accountStatus')">
                  {{ t(`adminMembers.account.${member.account_status}`) }}
                </td>
                <td :data-label="t('adminMembers.membershipStatus')">
                  {{ t(`adminMembers.status.${member.membership_status}`) }}
                </td>
                <td :data-label="t('adminMembers.departments')">
                  {{
                    member.department_slugs
                      .map((slug) => t(`adminMembers.department.${slug}`))
                      .join(t("adminMembers.separator")) || t("adminMembers.noDepartments")
                  }}
                </td>
              </tr>
            </tbody>
          </UiTable>
          <p v-else role="status">{{ t("adminMembers.noMatches") }}</p>
        </template>
      </MemberReadState>
      <nav class="admin-actions" :aria-label="t('adminMembers.pagination')">
        <UiButton
          type="button"
          variant="secondary"
          :disabled="!selection.cursors.length"
          @click="page(false)"
          >{{
            t("adminMembers.previous")
          }}</UiButton
        >
        <span aria-live="polite">{{
          t("adminMembers.page", { page: selection.cursors.length + 1 })
        }}</span>
        <UiButton
          type="button"
          variant="secondary"
          :disabled="!data?.next_cursor"
          @click="page(true)"
          >{{
            t("adminMembers.next")
          }}</UiButton
        >
      </nav>
    </UiCard>
  </section>
</template>
