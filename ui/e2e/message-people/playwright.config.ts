import { defineConfig } from "@playwright/test";
import path from "path";
import { fileURLToPath } from "url";
import { acceptanceOutput } from "../acceptanceOutput";

const __dirname = path.dirname(fileURLToPath(import.meta.url));

// The browser half of #3044's acceptance criteria, against the dev stack:
// the persona editor's setting, a message in the Inbox, the Messages choice in
// Settings and the run page's list of who was sent it.
export default defineConfig({
  outputDir: acceptanceOutput("message-people"),
  testDir: __dirname,
  testMatch: "*.spec.ts",
  timeout: 60_000,
  expect: { timeout: 20_000 },
  use: {
    baseURL: process.env["MSG_BASE_URL"],
    viewport: { width: 1280, height: 900 },
  },
  workers: 1,
  reporter: [["list"]],
});
