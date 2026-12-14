<script setup lang="ts">
import { UiProse } from "@neoverse-ui/vue";
import { computed } from "vue";
import { NuxtLink } from "#components";
import { parseSafeMarkdown } from "~/features/activity/markdown";

const props = defineProps<{ content: string }>();
const blocks = computed(() => parseSafeMarkdown(props.content));
</script>

<template>
  <UiProse v-if="blocks.length">
    <template v-for="(block, index) in blocks" :key="index">
      <h2 v-if="block.type === 'heading' && block.level === 2">
        <template v-for="(node, i) in block.inlines" :key="i">
          <strong v-if="node.type === 'strong'">{{ node.text }}</strong>
          <em v-else-if="node.type === 'em'">{{ node.text }}</em>
          <code v-else-if="node.type === 'code'">{{ node.text }}</code>
          <a
            v-else-if="node.type === 'link' && node.external"
            :href="node.href"
            target="_blank"
            rel="noopener noreferrer"
            >{{
              node.text
            }}</a
          >
          <NuxtLink v-else-if="node.type === 'link'" :to="node.href">{{ node.text }}</NuxtLink>
          <template v-else>{{ node.text }}</template>
        </template>
      </h2>
      <h3 v-else-if="block.type === 'heading' && block.level === 3">
        <template v-for="(node, i) in block.inlines" :key="i">{{ node.text }}</template>
      </h3>
      <h4 v-else-if="block.type === 'heading'">
        <template v-for="(node, i) in block.inlines" :key="i">{{ node.text }}</template>
      </h4>
      <p v-else-if="block.type === 'paragraph'">
        <template v-for="(node, i) in block.inlines" :key="i">
          <strong v-if="node.type === 'strong'">{{ node.text }}</strong>
          <em v-else-if="node.type === 'em'">{{ node.text }}</em>
          <code v-else-if="node.type === 'code'">{{ node.text }}</code>
          <a
            v-else-if="node.type === 'link' && node.external"
            :href="node.href"
            target="_blank"
            rel="noopener noreferrer"
            >{{
              node.text
            }}</a
          >
          <NuxtLink v-else-if="node.type === 'link'" :to="node.href">{{ node.text }}</NuxtLink>
          <template v-else>{{ node.text }}</template>
        </template>
      </p>
      <blockquote v-else-if="block.type === 'quote'">
        <p>
          <template v-for="(node, i) in block.inlines" :key="i">{{ node.text }}</template>
        </p>
      </blockquote>
      <pre v-else-if="block.type === 'code'"><code>{{ block.text }}</code></pre>
      <ol v-else-if="block.type === 'list' && block.ordered">
        <li v-for="(item, li) in block.items" :key="li">
          <template v-for="(node, i) in item" :key="i">
            <strong v-if="node.type === 'strong'">{{ node.text }}</strong>
            <em v-else-if="node.type === 'em'">{{ node.text }}</em>
            <code v-else-if="node.type === 'code'">{{ node.text }}</code>
            <a
              v-else-if="node.type === 'link' && node.external"
              :href="node.href"
              target="_blank"
              rel="noopener noreferrer"
              >{{
                node.text
              }}</a
            >
            <NuxtLink v-else-if="node.type === 'link'" :to="node.href">{{ node.text }}</NuxtLink>
            <template v-else>{{ node.text }}</template>
          </template>
        </li>
      </ol>
      <ul v-else-if="block.type === 'list'">
        <li v-for="(item, li) in block.items" :key="li">
          <template v-for="(node, i) in item" :key="i">
            <strong v-if="node.type === 'strong'">{{ node.text }}</strong>
            <em v-else-if="node.type === 'em'">{{ node.text }}</em>
            <code v-else-if="node.type === 'code'">{{ node.text }}</code>
            <a
              v-else-if="node.type === 'link' && node.external"
              :href="node.href"
              target="_blank"
              rel="noopener noreferrer"
              >{{
                node.text
              }}</a
            >
            <NuxtLink v-else-if="node.type === 'link'" :to="node.href">{{ node.text }}</NuxtLink>
            <template v-else>{{ node.text }}</template>
          </template>
        </li>
      </ul>
    </template>
  </UiProse>
</template>
