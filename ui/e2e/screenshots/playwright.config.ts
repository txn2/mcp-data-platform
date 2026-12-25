import { defineConfig } from "@playwright/test";
import path from "path";
import { fileURLToPath } from "url";

const __dirname = path.dirname(fileURLToPath(import.meta.url));

// Playwright WIPES `outputDir` before every run. It must never point at the
// screenshot destination, or a partial run (e.g. `-g <subset>`) deletes the
// whole committed screenshot set. Screenshots are written independently by
// screenshot.spec.ts to SCREENSHOT_OUTPUT_DIR (or docs/images/screenshots);
// this dir only holds Playwright's own traces/attachments and is gitignored.
const outputDir = path.resolve(__dirname, "../../test-results/screenshots");

// The port the MSW dev server is served on: 5273, a port `make dev` never
// takes (#2523). `reuseExistingServer` below cannot tell an MSW server from
// any other Vite on the same port, and `make dev` serves one without VITE_MSW
// on 5173, so a capture run defaulting there drove the live backend and failed
// at sign-in. TestPlaywrightDefaultsAvoidDevPorts (test/gates) fails when this
// default equals a fixed port dev/start.sh takes. E2E_PORT overrides it.
const PORT = Number(process.env["E2E_PORT"] ?? 5273);

export default defineConfig({
  testDir: ".",
  testMatch: "screenshot.spec.ts",
  timeout: 300_000,
  use: {
    baseURL: `http://localhost:${PORT}`,
    viewport: { width: 1440, height: 900 },
    reducedMotion: "reduce",
    colorScheme: "light",
    // A step whose control is not there fails in seconds, not at the test's timeout.
    actionTimeout: 10_000,
    navigationTimeout: 45_000,
  },
  workers: 1,
  retries: 0,
  reporter: [["list"]],
  webServer: {
    // dev:e2e starts Vite with V8's fast API calls off: Node 26 aborted the
    // server mid-suite ("Lazy deopt after a fast API call with return value
    // is unsupported", in Buffer.byteLength sending a 3.5 MB module), and every
    // page after it failed to connect. --bypass-lock (Vite 8.4) lets it start
    // beside the dev stack's own Vite, which the acceptance criteria run with.
    command: `VITE_MSW=true npm run dev:e2e -- --port ${PORT}`,
    port: PORT,
    reuseExistingServer: true,
    timeout: 30_000,
  },
  outputDir,
});
