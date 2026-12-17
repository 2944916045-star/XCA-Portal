import { shallowRef } from "vue";
import {
  type InvitationLink,
  listenForInvitationLinks,
} from "~/features/auth/session/invitation-link";

export default defineNuxtPlugin({
  name: "invitation-link",
  // Run before Nuxt creates web history and snapshots the initial URL.
  // 在 Nuxt 创建浏览器历史记录并保存初始地址前处理邀请。
  order: -60,
  setup(nuxtApp) {
    const invitationLink = shallowRef<InvitationLink | null>();
    const stop = listenForInvitationLinks(window, (link) => {
      invitationLink.value = link;
    });
    nuxtApp.vueApp.onUnmount(stop);
    return { provide: { invitationLink } };
  },
});
