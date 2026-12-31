import { defineConfig } from "@playwright/test";
import path from "path";
import { fileURLToPath } from "url";
import { acceptanceOutput } from "../acceptanceOutput";

const __dirname = path.dirname(fileURLToPath(import.meta.url));

// The browser half of #3724 and #3731, run by test/acceptance/issue_3724_test.go
// and issue_3731_test.go against the dev stack: how high the box is, a picture
// pasted into it and what the keyboard reaches need a real browser.
export default defineConfig({
  outputDir: acceptanceOutput("comments"),
  testDir: __dirname,
  testMatch: "*.spec.ts",
  timeout: 90_000,
  expect: { timeout: 20_000 },
  use: {
    baseURL: process.env["COMMENTS_BASE_URL"],
    viewport: { width: 1440, height: 900 },
    permissions: ["clipboard-read", "clipboard-write"],
  },
  workers: 1,
  reporter: [["list"]],
});
