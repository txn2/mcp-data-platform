import { defineConfig } from "@playwright/test";
import path from "path";
import { fileURLToPath } from "url";
import { acceptanceOutput } from "../acceptanceOutput";

const __dirname = path.dirname(fileURLToPath(import.meta.url));

// The browser half of #3706, #3707 and #3708, against the dev stack.
export default defineConfig({
  outputDir: acceptanceOutput("site-preview"),
  testDir: __dirname,
  testMatch: "*.spec.ts",
  timeout: 120_000,
  expect: { timeout: 20_000 },
  use: { baseURL: process.env["PORTAL_BASE_URL"], viewport: { width: 1280, height: 900 } },
  workers: 1,
  reporter: [["list"]],
});
