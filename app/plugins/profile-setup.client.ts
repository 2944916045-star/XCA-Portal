import { ACCOUNT_ROUTE, PROFILE_SETUP_ROUTE } from "~/config/site";
import { type AuthSnapshot, getAuthClient } from "~/features/auth/session/client";

export default defineNuxtPlugin((app) => {
  const router = useRouter();
  const auth = getAuthClient();

  // The explicit OIDC return and access to sign-out must remain available during setup.
  // 初始化期间保留单点登录的主动返回流程和退出登录入口。
  function redirect(session: AuthSnapshot) {
    if (
      session.status !== "authenticated" ||
      session.needsReconciliation ||
      !session.identity?.profile_setup_required
    )
      return;
    const { path, hash, query } = router.currentRoute.value;
    const account = path === ACCOUNT_ROUTE || path === `${ACCOUNT_ROUTE}/`;
    if ((path === "/" && !hash.startsWith("#oidc=")) || (account && query.section !== "security")) {
      void router.replace(PROFILE_SETUP_ROUTE);
    }
  }

  app.hook("app:mounted", () => {
    const check = () => redirect(auth.getSnapshot());
    const unsubscribe = auth.subscribe(redirect);
    const stop = router.afterEach(check);
    app.vueApp.onUnmount(() => {
      unsubscribe();
      stop();
    });
    check();
  });
});
