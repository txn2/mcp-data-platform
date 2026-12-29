import { defineConfig } from "@playwright/test";
import path from "path";
import { fileURLToPath } from "url";
import { acceptanceOutput } from "../acceptanceOutput";

const __dirname = path.dirname(fileURLToPath(import.meta.url));

// The browser half of #3704, against the dev stack: HTML files past 2 MB on
// every page that shows a file. test/acceptance/issue_3704_test.go stores them
// and names the pages.
export default defineConfig({
  outputDir: acceptanceOutput("large-html"),
  testDir: __dirname,
  testMatch: "*.spec.ts",
  timeout: 240_000,
  expect: { timeout: 60_000 },
  use: {
    baseURL: process.env["LARGE_HTML_BASE_URL"],
    viewport: { width: 1280, height: 900 },
    screenshot: "only-on-failure",
  },
  workers: 1,
  reporter: [["list"]],
});
