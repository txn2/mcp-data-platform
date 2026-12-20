import { test, expect, type Locator, type Page } from "@playwright/test";
import { authenticate } from "../screenshots/helpers/auth";

// An Add button that opens a form in place brings the form into view and
// focuses its first field; Cancel returns focus to the button (#3110). The
// window is short so each form opens below the fold, where it went unseen.
test.use({ viewport: { width: 1280, height: 480 } });

// opensInView clicks add and checks the form's first field is on screen and
// has focus, then that Cancel gives the focus back to add.
async function opensInView(page: Page, add: Locator, first: Locator): Promise<void> {
  await add.scrollIntoViewIfNeeded();
  await add.click();
  await expect(first).toBeFocused();
  await expect(first).toBeInViewport();
  await page.getByRole("button", { name: "Cancel", exact: true }).click();
  await expect(add).toBeFocused();
}

test.describe("Add forms open in view (#3110)", () => {
  test("Settings › Channels: Add channel", async ({ page }) => {
    await authenticate(page);
    await page.goto("/portal/admin/settings/channels");
    await expect(page.getByTestId("channel-list")).toBeVisible();
    await opensInView(page, page.getByTestId("channel-new"), page.getByTestId("channel-editor").getByLabel(/^Name/));
  });

  test("API catalogs: New catalog and Add spec", async ({ page }) => {
    await authenticate(page);
    await page.goto("/portal/admin/api-catalogs");
    await opensInView(
      page,
      page.getByRole("button", { name: "New catalog" }),
      page.getByLabel("Catalog name"),
    );

    await page.getByText("Salesforce REST API").first().click();
    const addSpec = page.getByRole("button", { name: "Add spec" });
    await expect(addSpec).toBeVisible();
    await opensInView(page, addSpec, page.getByLabel("Spec name"));
  });
});
