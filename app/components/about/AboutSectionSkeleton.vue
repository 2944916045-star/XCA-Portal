<script setup lang="ts">
import { UiCard, UiProse, UiSkeleton, UiSurface } from "@neoverse-ui/vue";
import AboutChapterNumeral from "./AboutChapterNumeral.vue";

const introLines = [88, 64, 92, 78, 89, 68, 90, 62] as const;
const valuesLines = [82, 60] as const;
const topicColumns = [
  [90, 66],
  [84, 62],
] as const;
const participateLines = [80, 56] as const;
const chipWidths = [4.5, 5, 4.5] as const;
const valueChipWidths = [4.2, 4.2, 4.2, 4.2] as const;
const stepPlaceholders = [0, 1, 2] as const;
</script>

<template>
  <!-- Mirror the four independent chapter compositions and widgets so lazy loading settles smoothly.
       骨架复刻四个独立章节的破框几何与微部件高度，确保懒加载切换正文时不发生明显重排。 -->
  <div class="about-card__content about-card__content--skeleton" aria-hidden="true" inert>
    <section class="about-chapter about-chapter--hero" data-about-chapter="hero">
      <div class="about-hero-grid">
        <AboutChapterNumeral class="about-chapter__numeral--hero" :digit="1" />
        <UiCard
          as="div"
          surface="auto"
          class="about-hero__carrier"
          data-neoverse-glass-edge-pass="css"
          data-about-depth="stage"
        >
          <UiProse as="div" measure="none" class="about-hero__content">
            <div class="about-hero__skeleton-title">
              <UiSkeleton
                variant="rect"
                width="38%"
                height="0.65lh"
                radius="var(--neoverse-radius-xs)"
              />
            </div>
            <p class="about-hero__skeleton-copy">
              <UiSkeleton
                v-for="(width, index) in introLines"
                :key="index"
                variant="text"
                :style="{ width: `${width}%` }"
              />
            </p>
            <div class="about-chip-row">
              <UiSkeleton
                v-for="(width, index) in chipWidths"
                :key="index"
                variant="rect"
                :width="`${width}rem`"
                height="1.25rem"
              />
            </div>
          </UiProse>
        </UiCard>
      </div>
    </section>

    <section class="about-chapter about-chapter--values" data-about-chapter="values">
      <div class="about-values-grid">
        <AboutChapterNumeral class="about-chapter__numeral--values" :digit="2" />
        <UiCard
          as="div"
          surface="auto"
          class="about-values__carrier"
          data-neoverse-glass-edge-pass="css"
          data-about-depth="stage"
        >
          <div class="about-values__head about-card__skeleton-block">
            <UiSkeleton variant="title" width="28%" />
          </div>
          <div class="about-values__body about-card__skeleton-block">
            <UiSkeleton
              v-for="(width, index) in valuesLines"
              :key="index"
              variant="text"
              :style="{ width: `${width}%` }"
            />
            <div class="about-card__skeleton-row">
              <UiSkeleton
                v-for="(width, index) in valueChipWidths"
                :key="index"
                variant="rect"
                :width="`${width}rem`"
                height="1.5rem"
              />
            </div>
          </div>
        </UiCard>
        <UiCard
          as="div"
          surface="auto"
          class="about-values__breakout"
          data-neoverse-glass-edge-pass="css"
          data-about-depth="foreground"
        >
          <div class="about-values__breakout-inner">
            <UiSkeleton
              variant="rect"
              width="62%"
              height="var(--neoverse-font-size-2xl)"
              radius="var(--neoverse-radius-xs)"
            />
          </div>
        </UiCard>
        <UiSurface
          surface="auto"
          class="about-values__mark"
          data-neoverse-glass-edge-pass="css"
          data-about-depth="object"
          aria-hidden="true"
        >
          <UiSkeleton variant="rect" width="56%" height="56%" radius="var(--neoverse-radius-md)" />
        </UiSurface>
      </div>
    </section>

    <section class="about-chapter about-chapter--topics" data-about-chapter="topics">
      <div class="about-topics-grid">
        <AboutChapterNumeral class="about-chapter__numeral--topics" :digit="3" />
        <UiCard
          as="div"
          surface="auto"
          class="about-topic about-topic--primary about-card__skeleton-column"
          data-neoverse-glass-edge-pass="css"
          data-about-depth="stage"
        >
          <UiSkeleton variant="title" />
          <UiSkeleton
            v-for="(width, index) in topicColumns[0]"
            :key="index"
            variant="text"
            :style="{ width: `${width}%` }"
          />
          <div class="about-card__skeleton-row">
            <UiSkeleton
              v-for="(width, index) in chipWidths"
              :key="index"
              variant="rect"
              :width="`${width}rem`"
              height="1.25rem"
            />
          </div>
        </UiCard>
        <UiCard
          as="div"
          surface="auto"
          class="about-topic about-topic--secondary about-card__skeleton-column"
          data-neoverse-glass-edge-pass="css"
          data-about-depth="foreground"
        >
          <UiSkeleton variant="title" />
          <UiSkeleton
            v-for="(width, index) in topicColumns[1]"
            :key="index"
            variant="text"
            :style="{ width: `${width}%` }"
          />
          <div class="about-card__skeleton-row">
            <UiSkeleton
              v-for="(width, index) in chipWidths"
              :key="index"
              variant="rect"
              :width="`${width}rem`"
              height="1.25rem"
            />
          </div>
        </UiCard>
      </div>
    </section>

    <section class="about-chapter about-chapter--participate" data-about-chapter="participate">
      <div class="about-participate-grid">
        <AboutChapterNumeral class="about-chapter__numeral--participate" :digit="4" />
        <UiCard
          as="div"
          surface="auto"
          class="about-participate__carrier"
          data-neoverse-glass-edge-pass="css"
          data-about-depth="stage"
        >
          <div class="about-participate__body about-card__skeleton-block">
            <UiSkeleton variant="title" width="36%" />
            <UiSkeleton
              v-for="(width, index) in participateLines"
              :key="index"
              variant="text"
              :style="{ width: `${width}%` }"
            />
            <div class="about-card__skeleton-steps">
              <UiSkeleton
                v-for="step in stepPlaceholders"
                :key="step"
                variant="rect"
                height="4.75rem"
              />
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
          <UiSkeleton variant="rect" class="about-card__skeleton-action" />
          <UiSkeleton variant="rect" class="about-card__skeleton-action" />
        </UiCard>
      </div>
    </section>
  </div>
</template>

<style scoped>
.about-hero__skeleton-title,
.about-hero__skeleton-copy {
  display: grid;
  grid-auto-rows: 1lh;
  align-items: center;
}
.about-hero__skeleton-copy {
  block-size: calc(var(--about-hero-skeleton-lines, 2) * 1lh);
  overflow: clip;
}
</style>
