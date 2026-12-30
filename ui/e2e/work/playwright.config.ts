import { defineConfig } from "@playwright/test";
import path from "path";
import { fileURLToPath } from "url";
import { acceptanceOutput } from "../acceptanceOutput";

const __dirname = path.dirname(fileURLToPath(import.meta.url));

// The browser half of the acceptance criteria of the page Work (#3709),
// against the dev stack: as the person whose key it is given.
export default defineConfig({
  outputDir: acceptanceOutput("work"),
  testDir: __dirname,
  testMatch: "*.spec.ts",
  timeout: 90_000,
  expect: { timeout: 20_000 },
  use: {
    baseURL: process.env["WORK_BASE_URL"],
    viewport: { width: 1440, height: 900 },
    reducedMotion: "reduce",
  },
  workers: 1,
  reporter: [["list"]],
});
