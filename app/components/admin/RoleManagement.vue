<script setup lang="ts">
import { shallowRef, watch } from "vue";
import { useAdmin } from "~/features/admin/context";
import type { RoleSelection } from "~/features/admin/role-change";
import {
  type AssignmentRequest,
  RoleAssignmentWorkflow,
} from "~/features/authorization/assignments";
import RoleAssignments from "./RoleAssignments.vue";
import RoleCandidates from "./RoleCandidates.vue";
import RoleCatalog from "./RoleCatalog.vue";
import RoleChangeDialog from "./RoleChangeDialog.vue";

const admin = useAdmin();
const selected = shallowRef<RoleSelection>();
let workflow: RoleAssignmentWorkflow | undefined;
function prepare(intent: AssignmentRequest) {
  workflow ??= new RoleAssignmentWorkflow();
  return workflow.prepare(intent);
}
function clear(action: RoleSelection["action"]) {
  if (selected.value?.action === action) selected.value = undefined;
}
watch(
  admin.actor,
  () => {
    selected.value = undefined;
  },
  { flush: "sync" },
);
</script>

<template>
  <div v-if="admin.actor.value" class="admin-stack">
    <RoleCatalog v-if="admin.can('rbac.catalog.read')" />
    <RoleCandidates
      v-if="admin.can('rbac.assignment.grant')"
      @select="selected = $event"
      @clear="clear('grant')"
    />
    <RoleAssignments
      v-if="admin.can('rbac.assignment.read')"
      @select="selected = $event"
      @clear="clear('revoke')"
    />
    <RoleChangeDialog
      v-if="
        selected &&
        selected.userId !== admin.actor.value &&
        admin.can(`rbac.assignment.${selected.action}`)
      "
      :key="selected.action === 'grant' ? selected.userId : selected.assignmentId"
      :target="selected"
      :prepare="prepare"
      @close="selected = undefined"
    />
  </div>
</template>
