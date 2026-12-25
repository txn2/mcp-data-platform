import { expect, test, type Page } from "@playwright/test";
import { authenticate } from "../screenshots/helpers/auth";

// APIs (#3424, #3425) and API catalogs (#3457 to #3459): finding an operation,
// calling it with one value, and keeping the description of a vendor current.

const PHONE = { width: 390, height: 844 };
const main = (page: Page) => page.getByRole("main");
const operations = (page: Page) => page.getByRole("region", { name: "Operations", exact: true });

async function open(page: Page, path: string, heading: string) {
  await authenticate(page);
  await page.goto(`/portal${path}`);
  await expect(page.getByRole("heading", { name: heading, level: 1 })).toBeVisible();
}

test("an operation is found by keyboard, tried with one value, and Back leads to the search", async ({ page }) => {
  await open(page, "/apis?connection=shop", "APIs");
  await page.getByRole("searchbox", { name: "Search the operations" }).fill("order");
  await expect(page).toHaveURL(/q=order/);
  await operations(page).getByRole("link", { name: /Reads one order/ }).press("Enter");
  await expect(page.getByRole("heading", { name: "Reads one order" })).toBeVisible();
  await page.getByRole("button", { name: "Try it…" }).press("Enter");
  const sheet = page.getByRole("dialog");
  await expect(sheet.getByText("your own access rules apply")).toBeVisible();
  await sheet.getByRole("textbox", { name: "order_id" }).fill("10482");
  await page.keyboard.press("Enter");
  await expect(main(page).getByText(/It worked, after 212 ms/)).toBeVisible();
  await page.goBack();
  await expect(page).toHaveURL(/connection=shop&q=order$/);
});

test("the list goes to the operation that is chosen beside it", async ({ page }) => {
  await open(page, "/apis?connection=shop", "APIs");
  await main(page).getByRole("link", { name: "Replaces the opening hours of a store" }).last().click();
  await expect(page.getByRole("heading", { name: "Replaces the opening hours of a store" })).toBeVisible();
  await expect(operations(page).locator("[aria-current=true]")).toBeInViewport({ ratio: 1 });
});

test("a copied command holds no key", async ({ page, context }) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await open(page, "/apis?connection=shop&spec=shop&op=create_access", "APIs");
  const request = main(page).getByRole("region", { name: "Request" });
  await request.getByRole("button", { name: /^Copy/ }).first().click();
  const copied = await page.evaluate(() => navigator.clipboard.readText());
  expect(copied).toContain("curl");
  expect(copied).toContain("$MCP_API_KEY");
});

test("on a phone the list and the operation take each other's place", async ({ page }) => {
  await page.setViewportSize(PHONE);
  await open(page, "/apis?connection=shop", "APIs");
  await page.getByRole("searchbox", { name: "Search the operations" }).fill("customer");
  await operations(page).getByRole("link", { name: /Deletes a customer/ }).click();
  await expect(operations(page)).toBeHidden();
  await page.getByRole("button", { name: "Try it…" }).click();
  await expect(page.getByRole("dialog").getByText(/The portal cannot undo it/)).toBeVisible();
});

test("a change of the vendor is read and used", async ({ page }) => {
  await open(page, "/admin/api-catalogs", "API catalogs");
  await main(page).getByRole("link", { name: "Shop", exact: true }).first().click();
  await page.getByRole("button", { name: "See what changed" }).click();
  await expect(page.getByText("3 operations that are removed or changed are used here.")).toBeVisible();
  await page.getByRole("button", { name: "Use the new one…" }).click();
  await page.getByRole("dialog", { name: "Use the new description?" }).getByRole("button", { name: "Use the new one" }).click();
  await expect(page.getByText("The new description is in use")).toBeVisible();
  await expect(page.getByRole("button", { name: "Use the new one…" })).toHaveCount(0);
});

test("an address that does not answer is named in its field, and what was typed stays", async ({ page }) => {
  await open(page, "/admin/api-catalogs", "API catalogs");
  await page.getByRole("button", { name: "Add an API" }).click();
  const sheet = page.getByRole("dialog");
  await sheet.getByRole("textbox", { name: /Web address/ }).fill("https://gone.example/openapi.yaml");
  await page.keyboard.press("Enter");
  await expect(sheet.getByText("The address did not answer. Check it, or choose a file.")).toBeVisible();
  await expect(sheet.getByRole("textbox", { name: /Web address/ })).toHaveValue("https://gone.example/openapi.yaml");
});
