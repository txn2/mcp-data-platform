import { defineConfig } from "@playwright/test";
import path from "path";
import { fileURLToPath } from "url";
import { acceptanceOutput } from "../acceptanceOutput";

const __dirname = path.dirname(fileURLToPath(import.meta.url));

// The browser half of the acceptance criteria of Home (#3650 to #3653),
// against the dev stack: each case runs as the person whose key it is given.
export default defineConfig({
  outputDir: acceptanceOutput("home"),
  testDir: __dirname,
  testMatch: "*.spec.ts",
  timeout: 90_000,
  expect: { timeout: 20_000 },
  use: {
    baseURL: process.env["HOME_BASE_URL"],
    viewport: { width: 1440, height: 900 },
    reducedMotion: "reduce",
  },
  workers: 1,
  reporter: [["list"]],
});
