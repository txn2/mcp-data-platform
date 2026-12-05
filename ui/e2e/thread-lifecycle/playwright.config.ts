import { defineConfig } from "@playwright/test";
import path from "path";
import { fileURLToPath } from "url";
import { acceptanceOutput } from "../acceptanceOutput";

const __dirname = path.dirname(fileURLToPath(import.meta.url));

// The browser half of #2908's acceptance criteria, against the dev stack: an
// owner asks a thread's author to validate and the author answers from
// Waiting on you, an asset's sign-off shows where its threads are listed, a
// knowledge page's thread is in Recent, and a person on the General feedback
// list resolves a General thread. The Go criteria check what each one did.
export default defineConfig({
  outputDir: acceptanceOutput("thread-lifecycle"),
  testDir: __dirname,
  testMatch: "*.spec.ts",
  timeout: 90_000,
  expect: { timeout: 20_000 },
  use: {
    baseURL: process.env["THREAD_BASE_URL"],
    viewport: { width: 1280, height: 900 },
  },
  workers: 1,
  reporter: [["list"]],
});
