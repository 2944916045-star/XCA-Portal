import { defineConfig } from "@playwright/test";

const port = Number(process.env.XCA_TEST_PORT ?? 4102);

export default defineConfig({
  testDir: "./tests/e2e",
  timeout: 300_000,
  expect: { timeout: 20_000 },
  retries: 1,
  workers: 1,
  fullyParallel: false,
  grepInvert: /@cinematic|@live-auth/,
  reporter: "line",
  use: {
    baseURL: `http://127.0.0.1:${port}`,
    browserName: "chromium",
    headless: true,
    viewport: { width: 1440, height: 900 },
    trace: "retain-on-failure",
  },
});
