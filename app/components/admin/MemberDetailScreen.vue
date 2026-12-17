<script setup lang="ts">
import { UiButton, UiCard, UiNotice, UiTable } from "@neoverse-ui/vue";
import { computed } from "vue";
import MemberEditor from "~/components/admin/MemberEditor.vue";
import MemberReadState from "~/components/admin/MemberReadState.vue";
import { useSiteLocale } from "~/composables/useSiteLocale";
import { useAdmin } from "~/features/admin/context";
import { memberDetail, membersPath } from "~/features/admin/member-records";
import { useAdminQuery } from "~/features/admin/query";
import { isUUID } from "~/utils/uuid";

const admin = useAdmin();
const { t, locale } = useSiteLocale();
const route = useRoute();
const id = computed(() =>
  typeof route.params.id === "string" ? route.params.id.toLowerCase() : "",
);
const {
  data: member,
  state,
  refresh,
} = useAdminQuery(
  () =>
    isUUID(id.value) && admin.can("membership.read") ? `${membersPath}/${id.value}` : undefined,
  (raw) => memberDetail(raw, id.value),
);
const dates = computed(
  () => new Intl.DateTimeFormat(locale.value, { dateStyle: "medium", timeStyle: "medium" }),
);
</script>

<template>
  <section class="admin-stack" data-testid="admin-member-detail">
    <header>
      <NuxtLink to="/admin/members">{{ t("adminMembers.back") }}</NuxtLink>
      <h2>{{ t("adminMembers.detail") }}</h2>
      <p>{{ t("adminMembers.detailHint") }}</p>
    </header>
    <UiNotice v-if="!isUUID(id)" variant="warning" role="status">{{
      t("adminMembers.notFound")
    }}</UiNotice>
    <MemberReadState v-else :state="state" variant="details" @refresh="refresh">
      <template v-if="member">
        <UiCard
          as="section"
          surface="auto"
          class="admin-panel admin-stack"
          data-testid="member-summary"
        >
          <h2>{{ member.display_name }}</h2>
          <dl class="admin-facts">
            <div>
              <dt>{{ t("adminMembers.id") }}</dt>
              <dd>{{ member.user_id }}</dd>
            </div>
            <div>
              <dt>{{ t("adminMembers.login") }}</dt>
              <dd>{{ member.login_name }}</dd>
            </div>
            <div>
              <dt>{{ t("adminMembers.accountStatus") }}</dt>
              <dd>{{ t(`adminMembers.account.${member.account_status}`) }}</dd>
            </div>
            <div>
              <dt>{{ t("adminMembers.membershipStatus") }}</dt>
              <dd data-testid="member-current-status">
                {{ t(`adminMembers.status.${member.membership_status}`) }}
              </dd>
            </div>
            <div>
              <dt>{{ t("adminMembers.joined") }}</dt>
              <dd>
                <time v-if="member.joined_at" :datetime="member.joined_at">{{
                  dates.format(new Date(member.joined_at))
                }}</time><template v-else>{{ t("adminMembers.noJoinDate") }}</template>
              </dd>
            </div>
            <div>
              <dt>{{ t("adminMembers.departments") }}</dt>
              <dd data-testid="member-current-departments">
                {{
                  member.department_slugs
                    .map((slug) => t(`adminMembers.department.${slug}`))
                    .join(t("adminMembers.separator")) || t("adminMembers.noDepartments")
                }}
              </dd>
            </div>
            <div>
              <dt>{{ t("adminMembers.version") }}</dt>
              <dd>{{ member.version }}</dd>
            </div>
          </dl>
          <div class="admin-actions">
            <UiButton type="button" variant="secondary" @click="refresh">{{
              t("adminMembers.retryRead")
            }}</UiButton>
          </div>
        </UiCard>
        <MemberEditor
          :key="`${admin.actor.value}:${member.user_id}:${member.version}`"
          :member="member"
          @refresh="refresh"
        />
        <UiCard as="section" surface="auto" class="admin-panel admin-stack">
          <h2>{{ t("adminMembers.history") }}</h2>
          <p>{{ t("adminMembers.historyLimit") }}</p>
          <h3>{{ t("adminMembers.statusHistory") }}</h3>
          <UiTable
            v-if="member.status_history.length"
            class="admin-table"
            :aria-label="t('adminMembers.statusHistory')"
          >
            <thead>
              <tr>
                <th scope="col">{{ t("adminMembers.changedAt") }}</th>
                <th scope="col">{{ t("adminMembers.before") }}</th>
                <th scope="col">{{ t("adminMembers.after") }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="(row, index) in member.status_history" :key="index">
                <td :data-label="t('adminMembers.changedAt')">
                  <time :datetime="row.changed_at">{{
                    dates.format(new Date(row.changed_at))
                  }}</time>
                </td>
                <td :data-label="t('adminMembers.before')">
                  {{ t(`adminMembers.status.${row.previous_status ?? "none"}`) }}
                </td>
                <td :data-label="t('adminMembers.after')">
                  {{ t(`adminMembers.status.${row.status}`) }}
                </td>
              </tr>
            </tbody>
          </UiTable>
          <p v-else>{{ t("adminMembers.noHistory") }}</p>
          <h3>{{ t("adminMembers.departmentHistory") }}</h3>
          <UiTable
            v-if="member.department_history.length"
            class="admin-table"
            :aria-label="t('adminMembers.departmentHistory')"
          >
            <thead>
              <tr>
                <th scope="col">{{ t("adminMembers.departmentFilter") }}</th>
                <th scope="col">{{ t("adminMembers.assignedAt") }}</th>
                <th scope="col">{{ t("adminMembers.endedAt") }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="(row, index) in member.department_history" :key="index">
                <td :data-label="t('adminMembers.departmentFilter')">
                  {{ t(`adminMembers.department.${row.department_slug}`) }}
                </td>
                <td :data-label="t('adminMembers.assignedAt')">
                  <time :datetime="row.assigned_at">{{
                    dates.format(new Date(row.assigned_at))
                  }}</time>
                </td>
                <td :data-label="t('adminMembers.endedAt')">
                  <time v-if="row.ended_at" :datetime="row.ended_at">{{
                    dates.format(new Date(row.ended_at))
                  }}</time><template v-else>{{ t("adminMembers.ongoing") }}</template>
                </td>
              </tr>
            </tbody>
          </UiTable>
          <p v-else>{{ t("adminMembers.noHistory") }}</p>
        </UiCard>
      </template>
    </MemberReadState>
  </section>
</template>
