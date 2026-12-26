import { expect, test, type Page } from "@playwright/test";

test.beforeEach(async ({ page }) => {
  await page.goto("/portal/gallery/page-not-found");
  await page.getByRole("heading", { name: "Page not found", level: 2 }).waitFor();
});
const shown = (page: Page, name: string) => page.locator(`section[data-specimen="${name}"]`);

test("it shows the address, says nothing was deleted, and offers where the link meant to go", async ({ page }) => {
  const part = shown(page, "A section nearly spelled");
  await expect(part.getByText("/portal/asets/weekly-sales")).toBeVisible();
  await expect(part).toContainText("The link may be outdated or incorrect.");
  await expect(part.getByRole("group", { name: "Did you mean" }).getByRole("link", { name: "Assets" })).toBeVisible();
  await expect(part.getByRole("group", { name: "Search results" }).getByRole("link")).toHaveCount(3);
});

test("Escape empties the search and keeps the cursor in it", async ({ page }) => {
  const field = shown(page, "Nothing found").getByRole("searchbox");
  await field.focus();
  await page.keyboard.press("Escape");
  await expect(field).toHaveValue("");
  await expect(field).toBeFocused();
  await expect(shown(page, "Nothing found")).toContainText("Enter at least two characters.");
});

test("a long address is folded, and opens in place", async ({ page }) => {
  const part = shown(page, "The longest");
  const address = part.locator("code");
  const folded = (await address.boundingBox())!.height;
  await part.getByRole("button", { name: "Show more" }).click();
  expect((await address.boundingBox())!.height).toBeGreaterThan(folded);
  await expect(part.getByRole("button", { name: "Show less" })).toBeFocused();
});
