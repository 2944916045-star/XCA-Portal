<script setup lang="ts">
import { UiDivider } from "@neoverse-ui/vue";
import { SITE } from "~/config/site";
import { ContextMenuHost, copyResult, useLinkMenu } from "~/features/context-menu";
import { TaglineFlame } from "~/features/tagline-flame";
import { translate } from "~/i18n";
import { copyrightYears } from "~/utils/copyright";

const { t } = useSiteLocale();
// The quotation is independent of the site language: both versions ship, and it opens in English.
// 引语不跟随站点语言：两种文案随组件提供，始终从英文开始。
const taglineTexts = {
  en: translate("en", "footer.tagline"),
  "zh-CN": translate("zh-CN", "footer.tagline"),
} as const;
const build = useRuntimeConfig().public.buildInfo;
// Resolve the year once during SSR so the hydration payload carries the same value.
// 年份在 SSR 解析一次，使水合数据携带同一个值。
const currentYear = useState<number>("xca-copyright-year", () => new Date().getFullYear());
const years = copyrightYears(currentYear.value);
// Print the short SHA with the commit time in one parenthesized stamp, like the repository.
// 把短 SHA 与提交时间打印成一个括号时间戳，与仓库记录一致。
const commitStamp = build
  ? build.committedAt
    ? `(${build.shortSha} @ ${build.committedAt})`
    : `(${build.shortSha})`
  : "";
// External destinations keep the current page, matching the about-page action links.
// 外部目标保留当前页面，与关于学社的操作链接一致。
const external = { target: "_blank", rel: "noopener noreferrer" } as const;
const menu = useLinkMenu(() => t("contextMenu.footer"), {
  // The commit row belongs to the build stamp: pressing any other footer link keeps the
  // ordinary link rows, so the SHA copy never appears where there is no commit to copy.
  // 提交行只属于构建时间戳：按到页脚其他链接时只保留普通链接行，没有提交可复制的
  // 位置不会出现该行。
  entries: (target) =>
    build && target?.closest(".site-footer__build-commit")
      ? [{ id: "copy-commit", label: t("contextMenu.copyCommitHash") }]
      : [],
  select: (id) => (id === "copy-commit" && build ? copyResult(build.shortSha, t) : undefined),
});
</script>

<template>
  <footer class="site-footer page-container" :ref="menu.regionRef">
    <ContextMenuHost :menu="menu" />
    <div class="site-footer__top">
      <div class="site-footer__identity">
        <div class="site-footer__lockup" role="img" :aria-label="t('footer.coBrandLabel')">
          <img class="site-footer__mark" :src="SITE.brand.mark" alt="">
          <UiDivider orientation="vertical" decorative class="site-footer__lockup-divider" />
          <img class="site-footer__wordmark" :src="SITE.brand.sharedUiMark" alt="">
        </div>
        <p class="site-footer__meta">
          <span class="site-footer__shared-ui">
            {{ t("footer.sharedUiLead") }}
            <a v-bind="external" class="ui-breadcrumb__link" :href="SITE.links.sharedUi">{{
              t("footer.sharedUi")
            }}</a>
            {{ t("footer.sharedUiTail") }}
          </span>
          <template v-if="build">
            <span class="site-footer__build">
              {{ t("footer.buildLabel") }}
              <a
                v-bind="external"
                class="ui-breadcrumb__link site-footer__build-status"
                :href="SITE.links.repository"
                >{{
                  t("footer.buildStatus")
                }}</a
              >
              <a
                v-bind="external"
                class="ui-breadcrumb__link site-footer__build-commit"
                :href="build.commitUrl"
                :aria-label="t('footer.buildCommitLabel', { sha: build.shortSha })"
                >{{
                  commitStamp
                }}</a
              >
            </span>
          </template>
        </p>
      </div>
      <TaglineFlame
        class="site-footer__tagline"
        :texts="taglineTexts"
        :hint="t('footer.taglineHint')"
      />
    </div>
    <div class="site-footer__bottom">
      <p class="site-footer__copyright">
        <span>{{ t("footer.copyright", { years }) }}</span>
        <a v-bind="external" class="ui-breadcrumb__link" :href="SITE.links.organization">{{
          t("footer.copyrightOrg")
        }}</a>
        <span aria-hidden="true">|</span>
        <a v-bind="external" class="ui-breadcrumb__link" :href="SITE.links.author">{{
          t("footer.copyrightAuthor")
        }}</a>
        <span aria-hidden="true">|</span>
        <span class="site-footer__legal">
          <NuxtLink class="ui-breadcrumb__link" :to="SITE.links.privacy">{{
            t("footer.legalPrivacy")
          }}</NuxtLink>
          <span aria-hidden="true">·</span>
          <NuxtLink class="ui-breadcrumb__link" :to="SITE.links.terms">{{
            t("footer.legalTerms")
          }}</NuxtLink>
        </span>
      </p>
      <p class="site-footer__licenses">
        <span class="site-footer__license">
          {{ t("footer.licenseCodeLead") }}
          <a v-bind="external" class="ui-breadcrumb__link" :href="SITE.links.license">{{
            t("footer.licenseCode")
          }}</a>
          {{ t("footer.licenseCodeTail") }}
        </span>
        <span class="site-footer__license">
          {{ t("footer.licenseContentLead") }}
          <a v-bind="external" class="ui-breadcrumb__link" :href="SITE.links.contentLicense">
            {{ t("footer.licenseContent") }}
          </a>
          {{ t("footer.licenseContentTail") }}
        </span>
      </p>
      <p class="site-footer__filing">
        <span>{{ t("footer.icpLead") }}</span>
        <a v-bind="external" class="ui-breadcrumb__link" :href="SITE.links.icpRegistry">{{
          SITE.filing.icpNumber
        }}</a>
      </p>
    </div>
  </footer>
</template>
