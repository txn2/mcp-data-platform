import { defineConfig } from "@playwright/test";
import path from "path";
import { fileURLToPath } from "url";
import { acceptanceOutput } from "../acceptanceOutput";

const __dirname = path.dirname(fileURLToPath(import.meta.url));

// The browser half of #2894's dialog criterion, against the dev stack: the
// Add address dialog shows what is addressed to the address and will follow
// the person before the administrator confirms, and refuses an address
// someone signed in with before Add.
export default defineConfig({
  outputDir: acceptanceOutput("people-alias"),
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
