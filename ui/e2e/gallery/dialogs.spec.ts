import { expect, test } from "@playwright/test";

test.beforeEach(async ({ page }) => {
  await page.goto("/portal/gallery/dialogs");
  await page.getByRole("heading", { name: "Dialogs and sheets" }).waitFor();
});

test("closing with something typed asks first, however it is closed", async ({ page }) => {
  const opener = page.getByRole("button", { name: "New project", exact: true });
  await opener.click();
  const sheet = page.getByRole("dialog", { name: "New project" });
  await expect(sheet.getByLabel("Name")).toBeFocused();
  await page.keyboard.type("Store openings");
  const question = page.getByRole("alertdialog", { name: "Close without saving?" });

  await page.keyboard.press("Escape");
  await expect(question).toBeVisible();
  await expect(question.getByRole("button", { name: "Keep editing" })).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(question).toBeHidden();
  await expect(sheet.getByLabel("Name")).toHaveValue("Store openings");
  await expect(sheet.getByLabel("Name")).toBeFocused();

  // For a few milliseconds after the question closes, Radix has not put its
  // listener for presses outside back. A person's next press comes later.
  await expect(async () => {
    await page.mouse.click(5, 5);
    await expect(question).toBeVisible({ timeout: 500 });
  }).toPass({ timeout: 10_000 });
  await question.getByRole("button", { name: "Keep editing" }).click();
  await sheet.getByRole("button", { name: "Close" }).click();
  await question.getByRole("button", { name: "Close without saving" }).click();
  await expect(sheet).toBeHidden();
  await expect(opener).toBeFocused();
});

test("with nothing typed it just closes, and the cursor goes back", async ({ page }) => {
  const opener = page.getByRole("button", { name: "New project", exact: true });
  await opener.click();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(opener).toBeFocused();
});

test("a failure keeps everything and offers to try again", async ({ page }) => {
  await page.getByRole("button", { name: "New project, refused" }).click();
  const sheet = page.getByRole("dialog", { name: "New project" });
  await sheet.getByLabel("Name").fill("Store openings");
  await page.keyboard.press("Enter");
  await expect(sheet.getByRole("button", { name: "Creating…" })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("alertdialog")).toHaveCount(0);
  await expect(sheet.getByRole("alert")).toContainText("The project was not created");
  await expect(sheet.getByLabel("Name")).toHaveValue("Store openings");
  await expect(sheet.getByRole("button", { name: "Try again" })).toBeVisible();
});

test("going back a step keeps the answers and says where one is", async ({ page }) => {
  await page.getByRole("button", { name: "New upload link" }).click();
  const sheet = page.getByRole("dialog", { name: "New upload link" });
  await sheet.getByLabel("Folder").fill("Spring sale");
  await page.keyboard.press("Control+Enter");
  await expect(sheet.getByRole("listitem").filter({ hasText: "Limits" })).toHaveAttribute("aria-current", "step");
  await expect(sheet.getByRole("heading", { name: "New upload link" })).toBeFocused();
  await sheet.getByRole("button", { name: "Back" }).first().click();
  await expect(sheet.getByLabel("Folder")).toHaveValue("Spring sale");
});

test("the title and the buttons stay in view while the middle scrolls", async ({ page }) => {
  await page.setViewportSize({ width: 1024, height: 420 });
  await page.getByRole("button", { name: "Edit details" }).click();
  const sheet = page.getByRole("dialog", { name: "Edit details" });
  await sheet.getByText("Line 12 of").scrollIntoViewIfNeeded();
  await expect(sheet.getByRole("heading", { name: "Edit details" })).toBeInViewport();
  await expect(sheet.getByRole("button", { name: "Save" })).toBeInViewport();
});

test("beside the page, the page can still be used", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.getByRole("button", { name: "Edit details" }).click();
  await page.getByRole("button", { name: "Older dialog" }).click();
  await expect(page.getByRole("dialog", { name: "Move 3 files" })).toBeVisible();
});

for (const [opener, width] of [["New project", 390], ["Close W-142", 390], ["Edit details", 390], ["Edit details", 1440]] as const) {
  test(`${opener} open at ${width} fits`, async ({ page }) => {
    await page.setViewportSize({ width, height: 800 });
    await page.getByRole("button", { name: opener, exact: true }).click();
    const box = (await page.getByRole("dialog").boundingBox())!;
    expect(box.x).toBeGreaterThanOrEqual(0);
    expect(box.x + box.width).toBeLessThanOrEqual(width);
    expect(box.y + box.height).toBeLessThanOrEqual(800);
    if (process.env.GALLERY_SHOTS) await page.screenshot({ path: `${process.env.GALLERY_SHOTS}/open-${opener.replace(/\W+/g, "-")}-${width}.png` });
  });
}

test("long text in a small box scrolls with the keys", async ({ page }) => {
  await page.goto("/portal/gallery/dialogs");
  const box = page.getByRole("group", { name: "Notice" });
  await box.focus();
  await page.keyboard.press("End");
  await expect.poll(() => box.evaluate((el) => el.scrollTop)).toBeGreaterThan(0);
});
