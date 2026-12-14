export default defineEventHandler((event) => {
  if (event.path.split("?")[0]?.replace(/\/$/, "") !== "/account") return;
  setResponseHeader(event, "Cache-Control", "private, no-store");
  setResponseHeader(event, "X-Robots-Tag", "noindex, nofollow");
});
