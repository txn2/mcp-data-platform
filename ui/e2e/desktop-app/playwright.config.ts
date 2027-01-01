import { defineConfig } from "@playwright/test";
import path from "path";
import { fileURLToPath } from "url";
import { acceptanceOutput } from "../acceptanceOutput";

const __dirname = path.dirname(fileURLToPath(import.meta.url));

// The browser half of #3720's acceptance criteria. It is run by
// test/acceptance/issue_3720_test.go, which names the platform it reads in
// DESKTOP_APP_BASE_URL; the identity provider is the dev stack's Keycloak.
export default defineConfig({
  outputDir: acceptanceOutput("desktop-app"),
  testDir: __dirname,
  testMatch: "*.spec.ts",
  timeout: 90_000,
  expect: { timeout: 20_000 },
  use: {
    baseURL: process.env["DESKTOP_APP_BASE_URL"],
    viewport: { width: 1280, height: 900 },
  },
  workers: 1,
  reporter: [["list"]],
});
