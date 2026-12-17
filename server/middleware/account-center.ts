import { defineEventHandler, setResponseHeader } from "h3";

export default defineEventHandler((event) => {
  const path = event.path.split("?")[0]?.toLowerCase().replace(/\/$/, "");
  const interaction = path === "/auth/consent" || path === "/auth/logout";
  const privateActivity =
    path !== undefined && /^\/activities\/[^/]+\/(checkin|console|pulse)$/.test(path);
  if (
    !interaction &&
    !privateActivity &&
    path !== "/account" &&
    path !== "/account/setup" &&
    path !== "/admin" &&
    !path?.startsWith("/admin/")
  ) {
    return;
  }
  if (interaction) {
    setResponseHeader(event, "Content-Security-Policy", "frame-ancestors 'none'");
    setResponseHeader(event, "X-Frame-Options", "DENY");
  }
  setResponseHeader(event, "Cache-Control", "private, no-store");
  setResponseHeader(event, "Referrer-Policy", "no-referrer");
  setResponseHeader(event, "X-Robots-Tag", "noindex, nofollow");
});
