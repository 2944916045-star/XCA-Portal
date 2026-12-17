<script setup lang="ts">
const { t } = useSiteLocale();

import { UiButton, UiField, UiInput, UiTerminalLine } from "@neoverse-ui/vue";
import { nextTick, ref, watch } from "vue";
import type { TerminalInteraction } from "../core/types";

const props = defineProps<{ interaction: TerminalInteraction; cancel: () => void }>();
const value = ref("");
const selected = ref(0);
const region = ref<HTMLElement>();
watch(
  () => props.interaction,
  async () => {
    value.value = "";
    selected.value = 0;
    await nextTick();
    region.value?.querySelector<HTMLElement>("input, button")?.focus({ preventScroll: true });
  },
  { immediate: true },
);
// A browser fill can emit change without input. Keep the field in sync across focus changes.
// 浏览器自动填充可能只触发 change，在焦点切换时也要保留填入的值。
function syncField(event: Event) {
  if (event.target instanceof HTMLInputElement) value.value = event.target.value;
}
function submit() {
  if (props.interaction.type !== "prompt") return;
  const field = region.value?.querySelector("input");
  if (!field) return;
  const answer = field.value;
  value.value = "";
  props.interaction.submit(answer);
}
function keydown(event: KeyboardEvent) {
  if (event.isComposing) return;
  if (event.key === "Escape" || (event.ctrlKey && event.key.toLowerCase() === "c")) {
    event.preventDefault();
    event.stopPropagation();
    value.value = "";
    props.cancel();
    return;
  }
  if (
    props.interaction.type !== "menu" ||
    !["ArrowUp", "ArrowDown", "Home", "End"].includes(event.key)
  )
    return;
  event.preventDefault();
  const length = props.interaction.items.length;
  selected.value =
    event.key === "Home"
      ? 0
      : event.key === "End"
        ? length - 1
        : (selected.value + (event.key === "ArrowDown" ? 1 : -1) + length) % length;
  region.value
    ?.querySelectorAll<HTMLButtonElement>("button[data-menu-item]")
    [selected.value]?.focus();
}
</script>
<template>
  <section
    ref="region"
    :aria-label="interaction.type === 'menu' ? interaction.title : interaction.label"
    class="xca-terminal-interaction"
    @keydown="keydown"
    @click.stop
  >
    <template v-if="interaction.type === 'menu'">
      <UiTerminalLine
        class="xca-terminal-line xca-terminal-interaction__title"
        kind="command"
        :text="interaction.title"
      />
      <div class="xca-terminal-menu" role="menu" :aria-label="interaction.title">
        <UiButton
          v-for="(item, index) in interaction.items"
          :key="item.id"
          role="menuitem"
          :tabindex="selected === index ? 0 : -1"
          data-menu-item
          :class="[
            'xca-terminal-menu__item',
            { 'xca-terminal-menu__item--selected': selected === index },
          ]"
          variant="ghost"
          size="sm"
          @focus="selected = index"
          @click="interaction.type === 'menu' && interaction.select(item.id)"
        >
          <span class="xca-terminal-menu__marker" aria-hidden="true">{{
            selected === index ? "❯" : "·"
          }}</span>
          <span class="xca-terminal-menu__label">{{ item.label }}</span>
          <UiTerminalLine
            v-if="item.description"
            class="xca-terminal-menu__description"
            tone="muted"
            :text="item.description"
          />
        </UiButton>
      </div>
    </template>
    <form
      v-else
      autocomplete="off"
      @input.capture="syncField"
      @change="syncField"
      @submit.prevent="submit"
    >
      <UiField
        v-slot="{ controlAttrs }"
        control-id="xca-interaction-input"
        :label="interaction.label"
        :description="interaction.description"
        :validation="interaction.error ? 'error' : 'none'"
        :message="interaction.error"
      >
        <div class="xca-terminal-interaction__input">
          <UiInput
            v-bind="controlAttrs"
            :model-value="value"
            :type="
              interaction.kind === 'secret'
                ? 'password'
                : interaction.kind === 'email'
                  ? 'email'
                  : 'text'
            "
            :inputmode="interaction.kind === 'otp' ? 'numeric' : undefined"
            autocapitalize="none"
            autocorrect="off"
            :spellcheck="false"
            :autocomplete="interaction.kind === 'otp' ? 'one-time-code' : 'off'"
            :pattern="interaction.kind === 'otp' ? '[0-9]{6}' : undefined"
            :required="interaction.kind === 'email' || interaction.kind === 'otp'"
          />
          <UiButton type="submit" size="sm">{{
            interaction.submitLabel ?? t("interaction.continue")
          }}</UiButton>
        </div>
      </UiField>
    </form>
    <div class="xca-terminal-interaction__footer">
      <UiButton
        variant="ghost"
        size="sm"
        @click="
          value = '';
          cancel();
        "
        >{{
          t("interaction.cancel")
        }}</UiButton
      >
    </div>
  </section>
</template>
