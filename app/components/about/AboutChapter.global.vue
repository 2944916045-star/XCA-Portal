<script setup lang="ts">
import { type StepFlowItem, UiCard, UiProse, UiStepFlow, UiSurface, UiTag } from "@neoverse-ui/vue";
import { computed, ref, watch } from "vue";
import SiteIcon from "~/components/site/SiteIcon.vue";
import { SITE } from "~/config/site";
import AboutChapterNumeral from "./AboutChapterNumeral.vue";

const { t } = useSiteLocale();
const mark = `url("${SITE.brand.mark}")`;

const heroPillars = [
  "about.hero.pillarDiscussion",
  "about.hero.pillarSharing",
  "about.hero.pillarProjects",
] as const;

const communityValues = [
  { icon: "sincerity", key: "intro.value.sincerity" },
  { icon: "inclusion", key: "intro.value.inclusion" },
  { icon: "harmony", key: "intro.value.harmony" },
  { icon: "passion", key: "intro.value.passion" },
] as const;

const primaryTopicTags = [
  "about.topics.primaryTag1",
  "about.topics.primaryTag2",
  "about.topics.primaryTag3",
] as const;

const secondaryTopicTags = [
  "about.topics.secondaryTag1",
  "about.topics.secondaryTag2",
  "about.topics.secondaryTag3",
] as const;

// Mirror the participation copy as three concrete entry steps without inventing unlaunched flows.
// 将参与正文映射为三个可落地的起步阶段，不虚构未开放流程。
const participateSteps = computed<readonly StepFlowItem[]>(() => [
  {
    id: "feedback",
    title: t("about.participate.step1Title"),
    description: t("about.participate.step1Desc"),
  },
  {
    id: "docs",
    title: t("about.participate.step2Title"),
    description: t("about.participate.step2Desc"),
  },
  {
    id: "collaborate",
    title: t("about.participate.step3Title"),
    description: t("about.participate.step3Desc"),
  },
]);

const stepFlow = ref<HTMLElement>();
watch(
  stepFlow,
  (element, _, onCleanup) => {
    if (!element) return;
    // UiStepFlow owns these nested surfaces; their rims must scroll with the enclosing card too.
    // 嵌套表面由 UiStepFlow 生成，其玻璃边缘也必须随外层卡片一起滚动。
    for (const surface of element.querySelectorAll("[data-surface]")) {
      surface.setAttribute("data-neoverse-glass-edge-pass", "css");
    }
    if (!window.matchMedia("(prefers-reduced-motion: no-preference)").matches) return;
    // Reveal the example once as it enters view, without replaying on scroll or locale changes.
    // 示例首次进入视口时播放一次，滚动或切换语言时不重播。
    const observer = new IntersectionObserver(
      ([entry]) => {
        if (!entry?.isIntersecting) return;
        element.dataset.aboutStepReveal = "";
        observer.disconnect();
      },
      { rootMargin: "0px 0px -15% 0px" },
    );
    observer.observe(element);
    onCleanup(() => observer.disconnect());
  },
  { flush: "post" },
);

// Keep Aurora Glass rims on their own scroll planes so they move and stack with their surfaces.
// 极光玻璃边缘留在各自的滚动层，随卡片一起移动并参与正常层叠。
defineProps<{
  variant: "hero" | "values" | "topics" | "participate";
}>();
</script>

<template>
  <section
    v-if="variant === 'hero'"
    id="about-hero"
    class="about-chapter about-chapter--hero"
    data-about-chapter="hero"
  >
    <div class="about-hero-grid">
      <AboutChapterNumeral class="about-chapter__numeral--hero" :digit="1" />
      <UiCard
        as="div"
        surface="auto"
        class="about-hero__carrier"
        data-neoverse-glass-edge-pass="css"
        data-about-depth="stage"
      >
        <UiProse as="div" measure="none" class="about-hero__content about-intro">
          <slot />
          <ul class="about-chip-row" :aria-label="t('about.hero.pillarsLabel')">
            <li v-for="key in heroPillars" :key="key">
              <UiTag size="sm">{{ t(key) }}</UiTag>
            </li>
          </ul>
        </UiProse>
      </UiCard>
    </div>
  </section>

  <section
    v-else-if="variant === 'values'"
    id="about-values"
    class="about-chapter about-chapter--values"
    data-about-chapter="values"
  >
    <div class="about-values-grid">
      <AboutChapterNumeral class="about-chapter__numeral--values" :digit="2" />
      <UiCard
        as="div"
        surface="auto"
        class="about-values__carrier"
        data-neoverse-glass-edge-pass="css"
        data-about-depth="stage"
      >
        <UiProse as="div" measure="none" class="about-values__head">
          <slot />
        </UiProse>
        <UiProse as="div" measure="none" class="about-values__body" data-neoverse-size-motion>
          <slot name="body" />
          <ul class="about-chip-row" :aria-label="t('about.rail.values')">
            <li v-for="item in communityValues" :key="item.icon">
              <UiTag size="md">
                <span class="about-value-chip">
                  <SiteIcon :name="item.icon" class="about-value-chip__icon" aria-hidden="true" />
                  <span>{{ t(item.key) }}</span>
                </span>
              </UiTag>
            </li>
          </ul>
        </UiProse>
      </UiCard>
      <UiCard
        as="div"
        surface="auto"
        class="about-values__breakout about-values"
        data-neoverse-glass-edge-pass="css"
        data-about-depth="foreground"
      >
        <span class="about-values__breakout-quote" aria-hidden="true">
          <svg viewBox="0 0 36 28" fill="none" aria-hidden="true" focusable="false">
            <path
              d="M13.4 3C6.9 5.2 2.8 10.3 2.8 16.9c0 4.6 2.9 7.8 6.8 7.8 3.5 0 6.1-2.5 6.1-5.9 0-3.2-2.3-5.6-5.4-5.6-.7 0-1.4.1-2 .4.6-3.1 2.7-5.8 6.3-7.3L13.4 3Zm17.5 0c-6.5 2.2-10.6 7.3-10.6 13.9 0 4.6 2.9 7.8 6.8 7.8 3.5 0 6.1-2.5 6.1-5.9 0-3.2-2.3-5.6-5.4-5.6-.7 0-1.4.1-2 .4.6-3.1 2.7-5.8 6.3-7.3L30.9 3Z"
              fill="currentColor"
            />
          </svg>
        </span>
        <UiProse as="div" measure="none" class="about-values__breakout-inner">
          <slot name="breakout" />
        </UiProse>
      </UiCard>
      <UiSurface
        surface="auto"
        class="about-values__mark"
        data-neoverse-glass-edge-pass="css"
        data-about-depth="object"
        aria-hidden="true"
      >
        <span :style="{ maskImage: mark }" />
      </UiSurface>
    </div>
  </section>

  <section
    v-else-if="variant === 'topics'"
    id="about-topics"
    class="about-chapter about-chapter--topics"
    data-about-chapter="topics"
  >
    <div class="about-topics-grid">
      <AboutChapterNumeral class="about-chapter__numeral--topics" :digit="3" />
      <UiCard
        as="section"
        surface="auto"
        class="about-topic about-topic--primary"
        data-neoverse-glass-edge-pass="css"
        data-about-depth="stage"
      >
        <UiProse as="div" measure="none" class="about-topic__prose">
          <slot name="primary" />
        </UiProse>
        <ul class="about-chip-row" :aria-label="t('about.topics.primaryLabel')">
          <li v-for="key in primaryTopicTags" :key="key">
            <UiTag size="sm">{{ t(key) }}</UiTag>
          </li>
        </ul>
      </UiCard>
      <UiCard
        as="section"
        surface="auto"
        class="about-topic about-topic--secondary"
        data-neoverse-glass-edge-pass="css"
        data-about-depth="foreground"
      >
        <UiProse as="div" measure="none" class="about-topic__prose">
          <slot name="secondary" />
        </UiProse>
        <ul class="about-chip-row" :aria-label="t('about.topics.secondaryLabel')">
          <li v-for="key in secondaryTopicTags" :key="key">
            <UiTag size="sm" variant="info">{{ t(key) }}</UiTag>
          </li>
        </ul>
      </UiCard>
    </div>
  </section>

  <section
    v-else
    id="about-participate"
    class="about-chapter about-chapter--participate"
    data-about-chapter="participate"
  >
    <div class="about-participate-grid">
      <AboutChapterNumeral class="about-chapter__numeral--participate" :digit="4" />
      <UiCard
        as="div"
        surface="auto"
        class="about-participate__carrier"
        data-neoverse-glass-edge-pass="css"
        data-about-depth="stage"
      >
        <div class="about-participate__body about-participate" data-neoverse-size-motion>
          <UiProse as="div" measure="none" class="about-participate__prose">
            <slot />
          </UiProse>
          <div ref="stepFlow" class="about-participate__steps">
            <UiStepFlow :items="participateSteps" :aria-label="t('about.participate.stepsLabel')" />
          </div>
        </div>
      </UiCard>
      <UiCard
        as="div"
        surface="auto"
        class="about-actions about-participate__dock"
        data-neoverse-glass-edge-pass="css"
        data-about-depth="foreground"
      >
        <slot name="actions" />
      </UiCard>
    </div>
  </section>
</template>

<style scoped>
.about-participate__steps {
  margin-block-start: var(--neoverse-space-6);
  padding: var(--neoverse-space-1);
}
@media (prefers-reduced-motion: no-preference) {
  .about-participate__steps[data-about-step-reveal] :deep(.ui-step-flow__item:nth-child(2)) {
    --about-step-delay: var(--neoverse-motion-duration-fast);
  }
  .about-participate__steps[data-about-step-reveal]
    :deep(.ui-step-flow__item:not(:last-child))::after {
    animation: about-step-reveal var(--neoverse-motion-duration-standard)
      var(--neoverse-motion-easing-standard) var(--about-step-delay, 0ms) backwards;
  }
  @keyframes about-step-reveal {
    from {
      opacity: 0;
    }
  }
}
</style>
