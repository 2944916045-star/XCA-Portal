import { oidcMetadataTarget, sendBackendProxy } from "../utils/backend-proxy";

export default defineEventHandler((event) => {
  if (!event.path.startsWith("/.well-known/")) return;
  const target = oidcMetadataTarget(event.path);
  if (!target) return;
  assertMethod(event, "GET", true);
  return sendBackendProxy(event, useRuntimeConfig(event), target);
});
