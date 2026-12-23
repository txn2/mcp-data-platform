import { defineConfig } from "@playwright/test";
import path from "path";
import { fileURLToPath } from "url";
import { acceptanceOutput } from "../acceptanceOutput";

const __dirname = path.dirname(fileURLToPath(import.meta.url));

// The browser half of #3561, against the dev stack: a person's page says
// where each persona came from and when an assigned one does not apply, and
// the dialog says assigned personas are added.
export default defineConfig({
  outputDir: acceptanceOutput("people-personas"),
  testDir: __dirname,
  testMatch: "*.spec.ts",
  timeout: 90_000,
  expect: { timeout: 20_000 },
  use: {
    baseURL: process.env["PEOPLE_BASE_URL"],
    viewport: { width: 1280, height: 900 },
  },
  workers: 1,
  reporter: [["list"]],
});
