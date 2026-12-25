import { test, expect } from "@playwright/test";
import path from "path";
import { fileURLToPath } from "url";
import fs from "fs";
import { openTile, result } from "./mcpapp-host";
import { mcpApps } from "./mcpapp-manifest";

const __dirname = path.dirname(fileURLToPath(import.meta.url));

const THEMES = ["light", "dark"] as const;
const OUTPUT_DIR =
  process.env["SCREENSHOT_OUTPUT_DIR"] ||
  path.resolve(__dirname, "..", "..", "..", "docs", "images", "screenshots");

for (const theme of THEMES) {
  const dir = path.join(OUTPUT_DIR, theme);
  if (!fs.existsSync(dir)) fs.mkdirSync(dir, { recursive: true });
}

test.describe("MCP App Screenshots", () => {
  for (const route of mcpApps) {
    for (const theme of THEMES) {
      const name = `app-${route.slug}-${theme}`;

      test(name, async ({ browser }) => {
        const context = await browser.newContext({
          viewport: { width: route.width, height: 500 },
          colorScheme: theme,
          reducedMotion: "reduce",
        });
        const page = await context.newPage();
        try {
          const frame = await openTile(page, {
            dir: route.dir,
            config: route.config,
            result: result(route.data, route.tile),
            width: route.width,
            context: { theme },
          });
          // Something from the result, so a tile that received nothing is not
          // captured as an empty picture by a passing test.
          await frame.getByText(route.waitFor).first().waitFor({ timeout: 15_000 });
          expect((await frame.locator("body").innerText()).trim().length).toBeGreaterThan(40);

          const shot = (fileName: string) =>
            page.locator("#app").screenshot({ path: path.join(OUTPUT_DIR, theme, fileName) });
          await shot(`${name}.png`);
          for (const view of route.views ?? []) {
            await frame.getByText(view.press, { exact: true }).click();
            await page.waitForTimeout(200);
            await shot(`app-${route.slug}-${view.suffix}-${theme}.png`);
          }
        } finally {
          await context.close();
        }
      });
    }
  }
});
