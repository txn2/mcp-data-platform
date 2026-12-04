import { defineConfig } from "@playwright/test";
import path from "path";
import { fileURLToPath } from "url";
import { acceptanceOutput } from "../acceptanceOutput";

const __dirname = path.dirname(fileURLToPath(import.meta.url));

// The browser half of #2895's acceptance criteria, against the dev stack: a
// Releases tab that fits a desktop and a phone with no sideways scroll, notes
// cut to two lines, a whole row that opens from a click and from Enter, and a
// removed release's page that offers nothing to do. vitest's DOM has no
// layout and no focus, so these need a real browser.
export default defineConfig({
  outputDir: acceptanceOutput("site-releases"),
  testDir: __dirname,
  testMatch: "*.spec.ts",
  timeout: 90_000,
  expect: { timeout: 20_000 },
  use: {
    baseURL: process.env["SITES_BASE_URL"],
    viewport: { width: 1280, height: 900 },
  },
  workers: 1,
  reporter: [["list"]],
});
