import { defineConfig } from "@playwright/test";
import path from "path";
import { fileURLToPath } from "url";
import { acceptanceOutput } from "../acceptanceOutput";

const __dirname = path.dirname(fileURLToPath(import.meta.url));

// The browser half of #3069's acceptance criteria, against the dev stack: the
// Events of the Dashboard narrow to one connection, and their route accepts what the
// page sends with every one of its filters set.
export default defineConfig({
  outputDir: acceptanceOutput("audit-connection"),
  testDir: __dirname,
  testMatch: "*.spec.ts",
  timeout: 90_000,
  expect: { timeout: 20_000 },
  use: {
    baseURL: process.env["AUDIT_BASE_URL"],
    viewport: { width: 1440, height: 900 },
  },
  workers: 1,
  reporter: [["list"]],
});
