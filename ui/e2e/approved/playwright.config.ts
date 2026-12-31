import { defineConfig } from "@playwright/test";

// In the browser image the portal runs outside the container. It is opened as
// localhost all the same, since a service worker needs a secure address.
const PORT = Number(process.env["E2E_PORT"] ?? 5273);
const outside = process.env["E2E_HOST"];

export default defineConfig({
  testDir: import.meta.dirname,
  timeout: 60_000,
  expect: { timeout: 10_000 },
  snapshotPathTemplate: "{testDir}/pictures/{arg}{ext}",
  use: {
    // A button that is not there is told at once, not when the time of the whole test is up.
    actionTimeout: 10_000,
    baseURL: `http://localhost:${PORT}`,
    reducedMotion: "reduce",
    timezoneId: "UTC",
    launchOptions: outside ? { args: [`--host-resolver-rules=MAP localhost ${outside}`] } : {},
  },
  fullyParallel: true,
  workers: 4,
  reporter: [["list"]],
  outputDir: "../../test-results/approved",
});
