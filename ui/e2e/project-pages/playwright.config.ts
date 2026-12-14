import { defineConfig } from "@playwright/test";
import path from "path";
import { fileURLToPath } from "url";
import { acceptanceOutput } from "../acceptanceOutput";

const __dirname = path.dirname(fileURLToPath(import.meta.url));

// The browser half of #3047's and #3048's acceptance criteria, against the
// running platform: a project's knowledge read inside the project, and what
// its work uses as a table on its Overview. The Go criteria make the project
// each case reads and check what the platform answers.
export default defineConfig({
  outputDir: acceptanceOutput("project-pages"),
  testDir: __dirname,
  testMatch: "*.spec.ts",
  timeout: 90_000,
  expect: { timeout: 20_000 },
  use: {
    baseURL: process.env["PROJECT_BASE_URL"],
    viewport: { width: 1280, height: 900 },
  },
  workers: 1,
  reporter: [["list"]],
});
