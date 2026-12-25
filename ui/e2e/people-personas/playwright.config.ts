import { defineConfig } from "@playwright/test";
import path from "path";
import { fileURLToPath } from "url";
import { acceptanceOutput } from "../acceptanceOutput";

const __dirname = path.dirname(fileURLToPath(import.meta.url));

// The browser half of #3561, against the dev stack: a person's page says
// what gives each persona and when one that was added does not count, and the
// form says that the others stay.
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
