import { defineConfig } from "@playwright/test";
import path from "path";
import { fileURLToPath } from "url";
import { acceptanceOutput } from "../acceptanceOutput";

const __dirname = path.dirname(fileURLToPath(import.meta.url));

// The browser half of #2906's read criterion, against the dev stack: the link
// a feedback email carries opens the thread it is about, and opening a thread
// in the portal marks it read. The Go criterion reads the Inbox before and
// after each case.
export default defineConfig({
  outputDir: acceptanceOutput("inbox-read"),
  testDir: __dirname,
  testMatch: "*.spec.ts",
  timeout: 90_000,
  expect: { timeout: 20_000 },
  use: {
    baseURL: process.env["INBOX_BASE_URL"],
    viewport: { width: 1280, height: 900 },
  },
  workers: 1,
  reporter: [["list"]],
});
