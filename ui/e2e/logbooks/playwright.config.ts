import { defineConfig } from "@playwright/test";
import path from "path";
import { fileURLToPath } from "url";
import { acceptanceOutput } from "../acceptanceOutput";

const __dirname = path.dirname(fileURLToPath(import.meta.url));

// The browser half of #3736, run by test/acceptance/issue_3736_test.go against
// the dev stack: which name stands over a value, and whether a wide logbook
// fits, need a real browser.
export default defineConfig({
  outputDir: acceptanceOutput("logbooks"),
  testDir: __dirname,
  testMatch: "*.spec.ts",
  timeout: 90_000,
  expect: { timeout: 20_000 },
  use: { baseURL: process.env["LOGBOOKS_BASE_URL"] },
  workers: 1,
  reporter: [["list"]],
});
