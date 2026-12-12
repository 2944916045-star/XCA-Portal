export default defineEventHandler((event) => {
  const path = event.path.split("?")[0]?.toLowerCase().replace(/\/$/, "");
  if (path !== "/account" && path !== "/admin" && !path?.startsWith("/admin/")) return;
  setResponseHeader(event, "Cache-Control", "private, no-store");
  setResponseHeader(event, "Referrer-Policy", "no-referrer");
  setResponseHeader(event, "X-Robots-Tag", "noindex, nofollow");
});
