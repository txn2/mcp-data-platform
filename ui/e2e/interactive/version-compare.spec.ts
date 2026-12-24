import { test, expect } from "@playwright/test";
import { authenticate } from "../screenshots/helpers/auth";

// Comparing an asset's versions on its page (#2600), in the assembled app: the
// current version's "What changed" opens the line diff against the version
// before it, with the counts, and an older version compares with the current.

test.describe("Asset version compare", () => {
  test("what changed in the current version opens its diff with the counts", async ({ page }) => {
    await authenticate(page);
    await page.goto("/portal/assets/ast-001");
    await page.getByRole("button", { name: "Show details" }).click();

    await page.getByRole("button", { name: "What changed in version 5" }).click();
    await expect(page.getByRole("dialog", { name: "Compare versions" })).toBeVisible();
    const window = page.getByTestId("version-compare");
    const lines = window.getByTestId("version-compare-lines");
    // It opens on the words a reader sees.
    await expect(window.getByTestId("version-compare-stats")).toHaveText("1 added, 1 removed");
    await expect(lines).toContainText("(v5)");
    await expect(lines).toContainText("(v4)");
    await expect(lines).not.toContainText("<h1>");

    await window.getByText("Code", { exact: true }).click();
    await expect(window.getByTestId("version-compare-stats")).toHaveText("2 added, 2 removed");
    await expect(lines).toContainText("<h1>");
  });
});
