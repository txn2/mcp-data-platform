import { defineConfig } from "@playwright/test";
import path from "path";
import { fileURLToPath } from "url";
import { acceptanceOutput } from "../acceptanceOutput";

const __dirname = path.dirname(fileURLToPath(import.meta.url));

// The browser half of #2463's criterion 5: every worked example the built-in
// visual pages carry, saved as an asset by test/acceptance/issue_2463_test.go,
// opened on its asset page 375 pixels wide, with neither the portal page nor
// the document inside it scrolling sideways. The test saves the assets and
// names them in PHONEFIT_CASES.
export default defineConfig({
  outputDir: acceptanceOutput("phone-fit"),
  testDir: __dirname,
  testMatch: "*.spec.ts",
  timeout: 120_000,
  expect: { timeout: 30_000 },
  use: {
    baseURL: process.env["PHONEFIT_BASE_URL"],
    viewport: { width: 375, height: 812 },
    isMobile: true,
    hasTouch: true,
  },
  workers: 1,
  reporter: [["list"]],
});
