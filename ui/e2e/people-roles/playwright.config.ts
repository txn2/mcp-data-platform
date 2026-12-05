import { defineConfig } from "@playwright/test";
import path from "path";
import { fileURLToPath } from "url";
import { acceptanceOutput } from "../acceptanceOutput";

const __dirname = path.dirname(fileURLToPath(import.meta.url));

// The browser half of #2902's dialog criterion, against the dev stack: the
// Add role dialog names the automation shared with a role before the
// administrator confirms, refuses the reserved prefix before Add, and the
// added role is listed on the Roles card.
export default defineConfig({
  outputDir: acceptanceOutput("people-roles"),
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
