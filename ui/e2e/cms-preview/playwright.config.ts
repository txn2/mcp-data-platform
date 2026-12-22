import { defineConfig } from "@playwright/test";
import path from "path";
import { fileURLToPath } from "url";
import { acceptanceOutput } from "../acceptanceOutput";

const __dirname = path.dirname(fileURLToPath(import.meta.url));

// The browser half of #3254's acceptance criteria: the CMS guide's editor with
// its preview in the editor, built from the guide's blocks by
// test/acceptance/issue_3254_test.go, which names the folder in CMS_PREVIEW_DIR.
export default defineConfig({
  outputDir: acceptanceOutput("cms-preview"),
  testDir: __dirname,
  testMatch: "*.spec.ts",
  timeout: 60_000,
  expect: { timeout: 10_000 },
  use: { viewport: { width: 1280, height: 900 } },
  workers: 1,
  reporter: [["list"]],
});
