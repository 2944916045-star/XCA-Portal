<script setup lang="ts">
withDefaults(defineProps<{ composition?: "chapters" | "exhibition" }>(), {
  composition: "chapters",
});
</script>

<template>
  <!-- Ambient XCA Aurora washes and drafting motifs behind the glass chapters.
       置于极光玻璃章节背后的 XCA 多色极光氛围光晕与工程制图元素。 -->
  <div
    class="about-backdrop"
    :class="{ 'about-backdrop--exhibition': composition === 'exhibition' }"
    aria-hidden="true"
  >
    <div class="about-backdrop__grid" />
    <div v-if="composition === 'chapters'" class="about-backdrop__motifs">
      <!-- Zone 1: terminal chevron & coordinate reticle tucked beside the hero stage.
           首章区：终端提示符折线与坐标刻度弧，呼应学社站点终端基因。 -->
      <svg
        class="about-backdrop__motif about-backdrop__motif--hero"
        viewBox="0 0 360 360"
        fill="none"
        aria-hidden="true"
        focusable="false"
      >
        <circle
          cx="180"
          cy="180"
          r="146"
          stroke="currentColor"
          stroke-dasharray="4 8"
          opacity="0.32"
        />
        <circle
          cx="180"
          cy="180"
          r="102"
          stroke="var(--neoverse-color-accent-secondary)"
          opacity="0.26"
        />
        <path d="M24 180h54M282 180h54M180 24v54M180 282v54" stroke="currentColor" opacity="0.28" />
        <path
          d="M148 156l26 24-26 24M186 204h34"
          stroke="var(--neoverse-color-accent-primary)"
          stroke-width="2"
          stroke-linecap="round"
          stroke-linejoin="round"
          opacity="0.58"
        />
        <circle
          cx="282"
          cy="180"
          r="4"
          fill="var(--neoverse-color-accent-primary)"
          opacity="0.65"
        />
        <circle
          cx="180"
          cy="78"
          r="3.5"
          fill="var(--neoverse-color-accent-secondary)"
          opacity="0.6"
        />
      </svg>

      <!-- Zone 2: interlocking geometric rings echoing inclusion & harmony behind chapter 2.
           第二章区：交叠几何双环与斜轴节点，呼应包容与和谐理念图形并为第二章玻璃提供折射。 -->
      <svg
        class="about-backdrop__motif about-backdrop__motif--values"
        viewBox="0 0 460 340"
        fill="none"
        aria-hidden="true"
        focusable="false"
      >
        <circle
          cx="178"
          cy="170"
          r="118"
          stroke="var(--neoverse-color-accent-tertiary)"
          opacity="0.3"
        />
        <circle
          cx="282"
          cy="170"
          r="118"
          stroke="var(--neoverse-color-accent-secondary)"
          opacity="0.28"
        />
        <circle
          cx="230"
          cy="170"
          r="56"
          stroke="currentColor"
          stroke-dasharray="3 6"
          opacity="0.28"
        />
        <path d="M44 268L416 72" stroke="currentColor" opacity="0.18" />
        <circle
          cx="230"
          cy="64"
          r="4.5"
          fill="var(--neoverse-color-accent-tertiary)"
          opacity="0.6"
        />
        <circle
          cx="230"
          cy="276"
          r="4.5"
          fill="var(--neoverse-color-accent-secondary)"
          opacity="0.6"
        />
        <circle cx="122" cy="227" r="3.5" fill="currentColor" opacity="0.4" />
        <circle
          cx="338"
          cy="113"
          r="3.5"
          fill="var(--neoverse-color-accent-primary)"
          opacity="0.55"
        />
      </svg>

      <!-- Zone 3: open-source branching spline placed to the right of the right topic pillar.
           第三章区：开源分支拓扑曲线置于右侧项目实践玻璃卡片外侧。 -->
      <svg
        class="about-backdrop__motif about-backdrop__motif--topics"
        viewBox="0 0 380 420"
        fill="none"
        aria-hidden="true"
        focusable="false"
      >
        <path
          d="M110 92c0 54 140 44 140 112v56c0 56-140 48-140 104"
          stroke="var(--neoverse-color-accent-primary)"
          stroke-width="1.75"
          opacity="0.42"
        />
        <path
          d="M250 184c0-36 74-36 74-78"
          stroke="var(--neoverse-color-accent-secondary)"
          stroke-dasharray="4 6"
          opacity="0.4"
        />
        <circle
          cx="110"
          cy="92"
          r="5.5"
          fill="var(--neoverse-color-surface-canvas)"
          stroke="var(--neoverse-color-accent-primary)"
          stroke-width="2"
          opacity="0.78"
        />
        <circle
          cx="250"
          cy="204"
          r="6"
          fill="var(--neoverse-color-accent-secondary)"
          opacity="0.68"
        />
        <circle
          cx="324"
          cy="106"
          r="4.5"
          fill="var(--neoverse-color-accent-tertiary)"
          opacity="0.62"
        />
        <circle
          cx="110"
          cy="364"
          r="5.5"
          fill="var(--neoverse-color-surface-canvas)"
          stroke="var(--neoverse-color-accent-primary)"
          stroke-width="2"
          opacity="0.78"
        />
      </svg>

      <!-- Zone 4: stepping architectural guide brackets leading toward the bottom-right action dock.
           第四章区：阶梯式工程引导折线，顺应参与步骤流向右下角操作底座。 -->
      <svg
        class="about-backdrop__motif about-backdrop__motif--participate"
        viewBox="0 0 420 260"
        fill="none"
        aria-hidden="true"
        focusable="false"
      >
        <path d="M24 210h112v-56h112v-56h148" stroke="currentColor" opacity="0.22" />
        <path
          d="M52 234h112v-56h112v-56h120"
          stroke="var(--neoverse-color-accent-tertiary)"
          stroke-dasharray="5 7"
          opacity="0.38"
        />
        <circle
          cx="136"
          cy="154"
          r="4"
          fill="var(--neoverse-color-accent-secondary)"
          opacity="0.58"
        />
        <circle
          cx="248"
          cy="98"
          r="4"
          fill="var(--neoverse-color-accent-tertiary)"
          opacity="0.62"
        />
        <circle cx="396" cy="98" r="5" fill="var(--neoverse-color-accent-primary)" opacity="0.7" />
      </svg>
    </div>
  </div>
</template>

<style scoped>
/* Full-bleed Aurora ambient washes + drafting backdrop with feathered top and bottom canvas fades.
   通栏极光多色氛围光晕与工程制图背景层，并在上下边缘以画布羽化渐变柔和衔接页头与页脚。 */
.about-backdrop {
  --about-glow-a: color-mix(in srgb, var(--neoverse-color-accent-primary) 22%, transparent);
  --about-glow-b: color-mix(in srgb, var(--neoverse-color-accent-secondary) 22%, transparent);
  --about-glow-c: color-mix(in srgb, var(--neoverse-color-accent-tertiary) 18%, transparent);
  position: absolute;
  inset-block-start: calc(var(--xca-site-header-height, var(--neoverse-space-22)) * -1);
  inset-block-end: calc(var(--neoverse-space-12) * -1);
  inset-inline: calc(50% - 50vw);
  z-index: 0;
  overflow: hidden;
  contain: layout paint style;
  pointer-events: none;
  color: var(--neoverse-color-border-strong, var(--neoverse-color-text-muted));
  background:
    radial-gradient(50rem 34rem at 82% 18rem, var(--about-glow-a), transparent 66%),
    radial-gradient(46rem 34rem at 14% 34rem, var(--about-glow-b), transparent 68%),
    radial-gradient(50rem 36rem at 18% 66rem, var(--about-glow-c), transparent 68%),
    radial-gradient(48rem 36rem at 84% 96rem, var(--about-glow-b), transparent 66%),
    radial-gradient(52rem 34rem at 44% calc(100% - 26rem), var(--about-glow-c), transparent 68%),
    radial-gradient(44rem 30rem at 86% calc(100% - 20rem), var(--about-glow-a), transparent 66%);
}
.about-backdrop--exhibition {
  background:
    radial-gradient(52rem 32rem at 78% 13rem, var(--about-glow-a), transparent 66%),
    radial-gradient(34rem 21rem at 16% 17rem, var(--about-glow-b), transparent 68%);
}
.about-backdrop::before,
.about-backdrop::after {
  content: "";
  position: absolute;
  inset-inline: 0;
  z-index: 2;
  pointer-events: none;
}
.about-backdrop::before {
  inset-block-start: 0;
  block-size: clamp(9rem, 18vh, 14rem);
  background: linear-gradient(
    to bottom,
    var(--neoverse-color-surface-canvas) 0%,
    color-mix(in srgb, var(--neoverse-color-surface-canvas) 78%, transparent) 34%,
    color-mix(in srgb, var(--neoverse-color-surface-canvas) 32%, transparent) 68%,
    transparent 100%
  );
}
.about-backdrop::after {
  inset-block-end: 0;
  block-size: clamp(14rem, 28vh, 22rem);
  background: linear-gradient(
    to top,
    var(--neoverse-color-surface-canvas) 0%,
    color-mix(in srgb, var(--neoverse-color-surface-canvas) 84%, transparent) 30%,
    color-mix(in srgb, var(--neoverse-color-surface-canvas) 38%, transparent) 64%,
    transparent 100%
  );
}
.about-backdrop__grid {
  position: absolute;
  inset: 0;
  background-image: radial-gradient(
    circle,
    color-mix(in srgb, var(--neoverse-color-text-muted) 22%, transparent) 1px,
    transparent 1px
  );
  background-size: 24px 24px;
}
.about-backdrop--exhibition .about-backdrop__grid {
  mask-image: linear-gradient(to bottom, black, transparent 48rem);
}
.about-backdrop__motifs {
  position: relative;
  z-index: 1;
  inline-size: min(
    calc(100% - 2 * var(--neoverse-layout-gutter-inline)),
    var(--neoverse-layout-page-max-width)
  );
  block-size: 100%;
  margin-inline: auto;
}
.about-backdrop__motif {
  position: absolute;
  display: block;
  height: auto;
}
.about-backdrop__motif--hero {
  inset-block-start: 8rem;
  inset-inline-start: -3rem;
  inline-size: clamp(14rem, 24vw, 22rem);
}
.about-backdrop__motif--values {
  inset-block-start: 44rem;
  inset-inline-end: -2rem;
  inline-size: clamp(18rem, 32vw, 29rem);
}
.about-backdrop__motif--topics {
  inset-block-start: 82rem;
  inset-inline-end: 0;
  inline-size: clamp(15rem, 26vw, 23rem);
}
.about-backdrop__motif--participate {
  inset-block-end: 9rem;
  inset-inline-start: -1rem;
  inline-size: clamp(18rem, 30vw, 26rem);
}
@media (max-width: 48rem) {
  .about-backdrop__motif {
    opacity: 0.45;
  }
}
</style>
