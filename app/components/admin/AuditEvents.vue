<script setup lang="ts">
import { UiTable } from "@neoverse-ui/vue";
import { NuxtLink } from "#components";
import { type AuditEvent, auditDetailLink } from "~/features/admin/audit";
import { useAuditDisplay } from "~/features/admin/audit-display";
import { isUUID } from "~/utils/uuid";

const props = defineProps<{ events: readonly AuditEvent[]; label: string }>();
const { t, time, operation, source, unknown } = useAuditDisplay();
</script>

<template>
  <UiTable v-if="props.events.length" class="admin-table" :aria-label="label">
    <thead>
      <tr>
        <th scope="col">{{ t("adminAudit.operation") }}</th>
        <th scope="col">{{ t("adminAudit.domain") }}</th>
        <th scope="col">{{ t("adminAudit.targetId") }}</th>
        <th scope="col">{{ t("adminAudit.source") }}</th>
        <th scope="col">{{ t("adminAudit.time") }}</th>
      </tr>
    </thead>
    <tbody>
      <tr v-for="event in events" :key="event.id">
        <td :data-label="t('adminAudit.operation')">
          <NuxtLink v-if="isUUID(event.id)" :to="auditDetailLink(event.id)" :prefetch="false">{{
            operation(event)
          }}</NuxtLink>
          <span v-else>{{ t("adminAudit.unknown") }}</span>
        </td>
        <td :data-label="t('adminAudit.domain')">{{ t(`adminAudit.domain.${event.domain}`) }}</td>
        <td
          :data-label="
            t(
              event.target_type === 'invitation'
                ? 'adminAudit.invitation_id'
                : 'adminAudit.target_user_id',
            )
          "
        >
          {{
            (event.target_type === "invitation" ? event.invitation_id : event.target_user_id) ??
            unknown()
          }}
        </td>
        <td :data-label="t('adminAudit.source')">{{ source(event.actor_source) }}</td>
        <td :data-label="t('adminAudit.time')">
          <time :datetime="event.occurred_at">{{ time(event.occurred_at) }}</time>
        </td>
      </tr>
    </tbody>
  </UiTable>
  <p v-else role="status">{{ t("adminAudit.empty") }}</p>
</template>
