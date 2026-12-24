import { defineConfig } from "@playwright/test";

// The component gallery, in a real browser: axe-core on every entry in both
// themes, phone rules, and each component by keyboard (#3267, #3268). The port
// and the server are those of the interactive suite; see its config.
const PORT = Number(process.env["E2E_PORT"] ?? 5273);

export default defineConfig({
  testDir: import.meta.dirname,
  testMatch: "*.spec.ts",
  timeout: 30_000,
  expect: { timeout: 5_000 },
  use: { baseURL: `http://localhost:${PORT}`, viewport: { width: 1440, height: 900 }, reducedMotion: "reduce" },
  workers: 4,
  reporter: [["list"]],
  webServer: {
    command: `VITE_MSW=true npm run dev:e2e -- --port ${PORT}`,
    port: PORT,
    reuseExistingServer: true,
    timeout: 30_000,
  },
  outputDir: "../../test-results/gallery",
});
