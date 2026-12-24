import { defineConfig } from "vitest/config";
import react from "@vitejs/plugin-react";
import path from "path";

export default defineConfig({
  plugins: [react()],
  resolve: {
    alias: {
      "@": path.resolve(__dirname, "./src"),
    },
  },
  test: {
    globals: true,
    environment: "jsdom",
    setupFiles: ["./src/test/setup.ts"],
    css: false,
    // Longer than one wait of src/test/setup.ts, so a wait that gives up says what it looked for.
    testTimeout: 30_000,
    // Exclude Playwright specs from vitest. They live under e2e/
    // and use @playwright/test, which throws when picked up by
    // vitest's runner ("test.describe() called here"). Vitest
    // owns *.test.ts(x); Playwright owns *.spec.ts.
    exclude: [
      "**/node_modules/**",
      "**/dist/**",
      "**/cypress/**",
      "**/.{idea,git,cache,output,temp}/**",
      "**/{karma,rollup,webpack,vite,vitest,jest,ava,babel,nyc,cypress,tsup,build,eslint,prettier}.config.*",
      "e2e/**/*.spec.ts",
    ],
  },
});
