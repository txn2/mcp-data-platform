import { defineConfig } from "@playwright/test";
import path from "path";
import { fileURLToPath } from "url";
import { acceptanceOutput } from "../acceptanceOutput";

const __dirname = path.dirname(fileURLToPath(import.meta.url));

// The browser half of #2907's acceptance criteria, against the dev stack:
// Waiting for you lists every source with one count on the rail, the tab and
// Home; a thread, an access request and an approval request are acted on in
// place; a person with neither Feedback nor Automations decides the request
// an email names them on; Home opens a knowledge page's thread; and a
// declined request reads Declined. The Go criteria check what each one did.
export default defineConfig({
  outputDir: acceptanceOutput("waiting-on-you"),
  testDir: __dirname,
  testMatch: "*.spec.ts",
  timeout: 90_000,
  expect: { timeout: 20_000 },
  use: {
    baseURL: process.env["WAIT_BASE_URL"],
    viewport: { width: 1280, height: 900 },
  },
  workers: 1,
  reporter: [["list"]],
});
