import { defineConfig } from "@playwright/test";
import path from "path";
import { fileURLToPath } from "url";
import { acceptanceOutput } from "../acceptanceOutput";

const __dirname = path.dirname(fileURLToPath(import.meta.url));

// The browser half of #2909's acceptance criteria, against the dev stack: the
// API Catalogs page sends a person to API changes in Admin > Settings, API
// change routing is edited there, and a channel's Delivery history opens
// filtered to that channel. The Go criteria check what each change does.
export default defineConfig({
  outputDir: acceptanceOutput("alert-routing"),
  testDir: __dirname,
  testMatch: "*.spec.ts",
  timeout: 90_000,
  expect: { timeout: 20_000 },
  use: {
    baseURL: process.env["ROUTING_BASE_URL"],
    viewport: { width: 1280, height: 900 },
  },
  workers: 1,
  reporter: [["list"]],
});
