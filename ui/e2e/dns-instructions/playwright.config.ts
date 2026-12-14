import { defineConfig } from "@playwright/test";
import path from "path";
import { fileURLToPath } from "url";
import { acceptanceOutput } from "../acceptanceOutput";

const __dirname = path.dirname(fileURLToPath(import.meta.url));

// The browser half of #3045's acceptance criteria, against the dev stack:
// where the DNS instructions are shown, to whom, and that nothing they carry
// runs. Only a real browser would run it.
export default defineConfig({
  outputDir: acceptanceOutput("dns-instructions"),
  testDir: __dirname,
  testMatch: "*.spec.ts",
  timeout: 60_000,
  expect: { timeout: 20_000 },
  use: {
    baseURL: process.env["DNS_BASE_URL"],
    viewport: { width: 1280, height: 900 },
  },
  workers: 1,
  reporter: [["list"]],
});
