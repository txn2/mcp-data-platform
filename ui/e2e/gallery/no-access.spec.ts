import { expect, test, type Page } from "@playwright/test";

test.beforeEach(async ({ page }) => {
  await page.goto("/portal/gallery/no-access");
  await page.getByRole("heading", { name: "No access" }).first().waitFor();
});
const shown = (page: Page, name: string) => page.locator(`section[data-specimen="${name}"]`);

test("nobody who is signed in is sent to sign in, and everyone has a way on", async ({ page }) => {
  await expect(page.locator("main, body").first()).not.toContainText("Sign in with");
  for (const name of ["A new account", "A page for administrators", "A section you do not have", "A thing someone else owns"]) {
    expect(await shown(page, name).locator("button, a[href]").count(), name).toBeGreaterThan(1);
  }
});

test("looking again says what it found, and the button is ready again", async ({ page }) => {
  const card = shown(page, "A new account").first();
  const look = card.getByRole("button", { name: "Check again" });
  await look.focus();
  await page.keyboard.press("Enter");
  await expect(card.getByRole("status")).toContainText("You still do not have access. Checked just now.");
  await expect(look).toBeFocused();
});

test("a request is sent with its reason, and then says what happens next", async ({ page }) => {
  const card = shown(page, "A thing someone else owns");
  await card.getByLabel("Reason").fill("For the meeting on Monday.");
  await card.getByRole("button", { name: "Request access" }).click();
  await expect(card.getByText("Requested just now, to view.")).toBeVisible();
  await expect(card.getByText("You wrote: “For the meeting on Monday.”")).toBeVisible();
  // The button is gone, so the cursor is on what was said in its place.
  await expect(card.locator(":focus")).toContainText("Requested just now, to view.");
});

test("a request that failed keeps the text", async ({ page }) => {
  const card = shown(page, "Could not be sent");
  await card.getByLabel("Reason").fill("For Monday.");
  await card.getByRole("button", { name: "Try again" }).click();
  await expect(card.getByRole("alert")).toContainText("The request could not be sent. Your text is kept.");
  await expect(card.getByLabel("Reason")).toHaveValue("For Monday.");
});
