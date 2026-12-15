<script setup lang="ts">
import SiteIcon from "~/components/site/SiteIcon.vue";
import type { Role } from "~/features/authorization/client";

const icons = {
  access_admin: "roles",
  activity_admin: "activities",
  membership_admin: "members",
} as const satisfies Record<Role, string>;

defineProps<{ roles: readonly { role: Role }[] }>();
const { t } = useSiteLocale();
</script>

<template>
  <ul class="management-roles">
    <template v-for="(icon, role) in icons" :key="role">
      <li v-if="roles.some((entry) => entry.role === role)">
        <span aria-hidden="true"><SiteIcon :name="icon" /></span>
        <div>
          <strong>{{ t(`accountPermissions.${role}`) }}</strong>
          <p>{{ t(`accountPermissions.${role}Description`) }}</p>
        </div>
      </li>
    </template>
  </ul>
</template>

<style scoped>
.management-roles {
  container-type: inline-size;
  display: flex;
  flex-wrap: wrap;
  gap: var(--neoverse-space-4) var(--neoverse-space-6);
  margin: 0;
  padding: 0;
  list-style: none;
}

li {
  display: grid;
  grid-template-columns: auto minmax(0, 1fr);
  align-items: start;
  gap: var(--neoverse-space-3);
  flex: 1 1 100%;
  min-inline-size: 0;
  overflow-wrap: anywhere;
}

@container (min-width: 48rem) {
  li {
    flex-basis: 0;
  }
}

span {
  display: grid;
  place-items: center;
  inline-size: var(--neoverse-space-9);
  aspect-ratio: 1;
  border-radius: var(--neoverse-radius-md);
  background: var(--neoverse-color-accent-soft);
  color: var(--neoverse-color-accent-primary);
}

svg {
  inline-size: var(--neoverse-icon-size-lg);
  block-size: var(--neoverse-icon-size-lg);
}

strong {
  font-weight: var(--neoverse-font-weight-semibold);
}

.management-roles p {
  margin: var(--neoverse-space-1) 0 0;
  text-wrap: balance;
  font-size: var(--neoverse-font-size-sm);
  line-height: var(--neoverse-line-height-relaxed);
  color: var(--neoverse-color-text-secondary);
}
</style>
