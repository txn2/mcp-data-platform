import { test, expect } from "@playwright/test";
import { chooseLook, documentSeesDark, openDocument, osScheme, storeTheme } from "./helpers/documentTheme";

// On a light OS: an HTML asset's document is light until the reader picks
// dark, and then it is dark, whatever the OS says (#1789).

test.use(osScheme("light"));

test("with no choice made, the document follows the OS", async ({ page }) => {
  await storeTheme(page, "system");
  const frame = await openDocument(page);
  await expect.poll(() => documentSeesDark(frame)).toBe(false);
});

test("a reader who picked dark gets a dark document", async ({ page }) => {
  await storeTheme(page, "dark");
  const frame = await openDocument(page);
  await expect.poll(() => documentSeesDark(frame)).toBe(true);
});

test("the document follows the look chosen in the account menu", async ({ page }) => {
  await storeTheme(page, "system");
  const frame = await openDocument(page);

  await chooseLook(page, "Dark");
  await expect.poll(() => documentSeesDark(frame)).toBe(true);

  await chooseLook(page, "As on this device");
  await expect.poll(() => documentSeesDark(frame)).toBe(false);
});
