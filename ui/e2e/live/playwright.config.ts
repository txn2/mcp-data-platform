import { defineConfig } from "@playwright/test";
import path from "path";
import { fileURLToPath } from "url";
import { acceptanceOutput } from "../acceptanceOutput";

const __dirname = path.dirname(fileURLToPath(import.meta.url));

// The browser half of #3601, run by test/acceptance/issue_3601_test.go against
// the dev stack: what an open page shows by itself, after a time without a
// network, and behind a proxy that lets no stream through.
export default defineConfig({
  outputDir: acceptanceOutput("live"),
  testDir: __dirname,
  testMatch: "*.spec.ts",
  timeout: 180_000,
  expect: { timeout: 20_000 },
  use: {
    baseURL: process.env["LIVE_BASE_URL"],
    viewport: { width: 1440, height: 900 },
  },
  workers: 1,
  reporter: [["list"]],
});
