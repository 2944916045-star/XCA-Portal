import { sendBackendProxy } from "../../utils/backend-proxy";

export default defineEventHandler((event) => sendBackendProxy(event, useRuntimeConfig(event)));
