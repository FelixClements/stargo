import { defineConfig } from "@playwright/test";

export default defineConfig({
  testDir: ".",
  outputDir: "results",
  workers: 1,
  reporter: "list",
  timeout: 30_000,
  use: { baseURL: "http://localhost:4100", trace: "retain-on-failure" },
  projects: [
    { name: "computer", use: { viewport: { width: 1280, height: 800 } } },
    { name: "phone", use: { viewport: { width: 375, height: 667 }, isMobile: true, hasTouch: true } },
  ],
});
