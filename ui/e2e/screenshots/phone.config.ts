import { defineConfig } from "@playwright/test";
import path from "path";
import { fileURLToPath } from "url";

const __dirname = path.dirname(fileURLToPath(import.meta.url));

// The phone-width pass over the screenshot route manifest (#2463): every
// route, signed in as an administrator and as a non-admin, at a phone's width
// and a tablet's.
// It fails on a route whose page scrolls sideways or whose dialog is wider than
// the screen. PHONE_CAPTURE=1 also writes a screenshot of each route to
// build/phone-width/ for review; the gate itself writes only the report.
//
// Playwright wipes outputDir before a run, so it is never the screenshot
// directory (see playwright.config.ts).
const outputDir = path.resolve(__dirname, "../../test-results/phone-width");

// The MSW dev server's port, the same default as the desktop suite: one
// `make dev` never takes (#2523).
const PORT = Number(process.env["E2E_PORT"] ?? 5273);

export default defineConfig({
  testDir: ".",
  testMatch: ["phone.spec.ts", "phonefit.spec.ts"],
  timeout: 120_000,
  use: {
    baseURL: `http://localhost:${PORT}`,
    reducedMotion: "reduce",
    colorScheme: "light",
    // A capture's step that clicks a control a phone does not show fails
    // here in seconds and is reported beside the route, rather than holding
    // the test to its timeout (Playwright's own action timeout is none).
    actionTimeout: 8_000,
    navigationTimeout: 20_000,
  },
  workers: Number(process.env["PHONE_WORKERS"] ?? 6),
  fullyParallel: true,
  // On CI the dev server sometimes compiles a route past the shell wait on a
  // loaded runner; a page that does not fit a phone fails every attempt, so
  // a retry answers only the slow draw (#2857).
  retries: process.env["CI"] ? 2 : 0,
  reporter: [["list"]],
  webServer: {
    // The proxy behind the mocks points at a port nothing listens on. A request
    // the mocks do not answer passes through to it, and with a platform on the
    // default :8080 (the acceptance runner's stack) that answered 401, which
    // signs the portal out as "Your session has expired" and read as a page
    // with no navigation (#2857). Here it fails as it does with no platform.
    // dev:e2e starts Vite with V8's fast API calls off: Node 26 aborted the
    // server mid-suite ("Lazy deopt after a fast API call with return value
    // is unsupported", in Buffer.byteLength sending a 3.5 MB module), and every
    // page after it failed to connect. --bypass-lock (Vite 8.4) lets it start
    // beside the dev stack's own Vite, which the acceptance criteria run with.
    command: `VITE_API_TARGET=http://127.0.0.1:9 VITE_MSW=true npm run dev:e2e -- --port ${PORT}`,
    port: PORT,
    reuseExistingServer: true,
    timeout: 60_000,
  },
  outputDir,
});
