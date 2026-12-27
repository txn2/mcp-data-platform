import { defineConfig } from "@playwright/test";
import path from "path";
import { fileURLToPath } from "url";
import { acceptanceOutput } from "../acceptanceOutput";

const __dirname = path.dirname(fileURLToPath(import.meta.url));

// The browser half of the acceptance criteria of #3636 and #3637, against the dev
// stack: what a person does to bring files into a library and its folders. The Go
// criteria make the project and check what each case did.
export default defineConfig({
  outputDir: acceptanceOutput("resource-upload"),
  testDir: __dirname,
  testMatch: "*.spec.ts",
  timeout: 90_000,
  expect: { timeout: 20_000 },
  use: {
    baseURL: process.env["UPLOAD_BASE_URL"],
    viewport: { width: 1280, height: 900 },
  },
  workers: 1,
  reporter: [["list"]],
});
