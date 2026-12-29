import { defineConfig } from "@playwright/test";

export default defineConfig({
  testDir: ".",
  outputDir: "results",
  workers: 1,
  reporter: "list",
  timeout: 30_000,
  use: { baseURL: "http://localhost:4100", trace: "retain-on-failure" },
});
