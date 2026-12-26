import { expect, test } from "@playwright/test";

test("the full date is one touch away, and Escape hides it", async ({ page }) => {
  await page.goto("/portal/gallery/values");
  const today = page.getByRole("button", { name: "3 hours ago" });
  // Scrolling hides a hint, so the page is still before the press.
  await today.scrollIntoViewIfNeeded();
  await page.waitForTimeout(200);
  await today.click();
  await expect(page.getByRole("tooltip")).toContainText("Tuesday, December 22, 2026, 1:00 PM");
  await page.keyboard.press("Escape");
  await expect(page.getByRole("tooltip")).toHaveCount(0);
});

test("an identifier is copied whole, and a refusal is said", async ({ page, context }) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await page.goto("/portal/gallery/values");
  await page.getByRole("button", { name: /ast_01jf…rhce/ }).click();
  await expect(page.getByRole("button", { name: "Copied, the identifier" })).toBeVisible();
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe("ast_01jf8q2m7x4kv9tn3b6wz5rhce");

  await page.reload();
  await page.evaluate(() => { navigator.clipboard.writeText = () => Promise.reject(new Error("refused")); });
  await page.getByRole("button", { name: /ast_01jf…rhce/ }).click();
  await expect(page.getByText("The text could not be copied automatically. It is selected, so you can copy it manually.")).toBeVisible();
  expect(await page.evaluate(() => getSelection()?.toString())).toBe("ast_01jf8q2m7x4kv9tn3b6wz5rhce");
});

test("what the words mean lists the words of the page", async ({ page }) => {
  await page.goto("/portal/gallery/values");
  await page.getByRole("button", { name: "Status meanings" }).click();
  await expect(page.getByRole("dialog").getByText("Finished, but some parts failed.")).toBeVisible();
});

test("a failed load counts the tries and keeps the details one press away", async ({ page }) => {
  await page.goto("/portal/gallery/page-states");
  const failed = page.locator('[data-specimen="Could not be loaded"]');
  await expect(failed.getByText("502 Bad Gateway")).toBeHidden();
  await failed.getByText("Details for support").first().click();
  await expect(failed.getByText("502 Bad Gateway")).toBeVisible();
  await failed.getByRole("button", { name: "Try again" }).click();
  await expect(failed.getByText("Tried twice.")).toBeVisible();
});

test("a slow load says so, then offers to wait or not", async ({ page }) => {
  await page.clock.install();
  await page.goto("/portal/gallery/page-states");
  const loading = page.locator('[data-specimen="Loading"]');
  await loading.waitFor();
  await expect(loading.getByText("Still loading…")).toHaveCount(0);
  await page.clock.runFor(4_500);
  await expect(loading.getByText("Still loading…")).toBeVisible();
  await page.clock.runFor(11_000);
  await expect(loading.getByText("This is taking longer than expected.")).toBeVisible();
});
