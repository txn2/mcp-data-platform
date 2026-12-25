import { test, expect } from "@playwright/test";
import { authenticate } from "../screenshots/helpers/auth";

// A press outside a sheet does not lose what was typed in it (#2468): the
// portal asks first. The reported case is adding an API.

test("a press beside the sheet asks before what was typed is lost", async ({ page }) => {
  await authenticate(page);
  await page.goto("/portal/admin/api-catalogs");
  await page.getByRole("button", { name: "Add an API" }).click();
  const sheet = page.getByRole("dialog", { name: /Add an API/ });
  const address = sheet.getByRole("textbox", { name: /Web address/ });
  await address.fill("https://api.example.com/openapi.yaml");
  // The top-left corner of the page, well outside the sheet.
  await page.mouse.click(5, 5);
  await expect(page.getByText("Your text will be lost.")).toBeVisible();
  await page.getByRole("button", { name: "Keep editing" }).click();
  await expect(address).toHaveValue("https://api.example.com/openapi.yaml");
});
