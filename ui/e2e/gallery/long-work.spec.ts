import { expect, test, type Page } from "@playwright/test";

test.beforeEach(async ({ page }) => {
  await page.goto("/portal/gallery/long-work");
  await page.getByRole("heading", { name: "Long-running work" }).waitFor();
});

const specimen = (page: Page, name: string) => page.locator(`[data-specimen="${name}"]`);
const live = (page: Page) => specimen(page, "One that runs");

test("a bar shows a share only when something is counted", async ({ page }) => {
  const counted = specimen(page, "Running").getByRole("progressbar");
  await expect(counted).toHaveAttribute("aria-valuenow", "67");
  await expect(specimen(page, "Running")).toContainText("Step 2 of 4: 806 of 1,204 files");
  await expect(specimen(page, "Running").getByText(/1 min 1\d s so far/)).toBeVisible();
  const not = specimen(page, "Longer than usual, not counted, and stopping is refused");
  await expect(not.getByRole("progressbar")).not.toHaveAttribute("aria-valuenow", /.*/);
  await expect(not).toContainText("This takes longer than usual.");
});

test("stopping says first what is kept, and then what came of it", async ({ page }) => {
  await live(page).getByRole("button", { name: "Release to staging" }).click();
  await live(page).getByRole("button", { name: "Stop" }).click();
  const question = page.getByRole("dialog", { name: "Stop releasing?" });
  await expect(question).toContainText("Visitors keep seeing version 14.");
  await expect(question.getByRole("button", { name: "Let it go on" })).toBeFocused();
  await question.getByRole("button", { name: "Stop releasing" }).click();
  await expect(live(page).getByRole("heading", { name: "You stopped it" })).toBeFocused();
});

test("when it ends the cursor goes to the result, and the question goes away", async ({ page }) => {
  await live(page).getByRole("button", { name: "Release to staging" }).click();
  await live(page).getByRole("button", { name: "Stop" }).click();
  await expect(page.getByRole("dialog")).toBeVisible();
  await expect(live(page).getByRole("heading", { name: "Version 15 is on staging" })).toBeVisible({ timeout: 12_000 });
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(live(page).getByRole("heading", { name: "Version 15 is on staging" })).toBeFocused();
});

test("somebody busy elsewhere keeps the cursor when it ends", async ({ page }) => {
  await live(page).getByRole("button", { name: "Release to staging" }).click();
  const other = specimen(page, "Failed").getByRole("button", { name: "Open the page" });
  await other.focus();
  await expect(live(page).getByRole("heading", { name: "Version 15 is on staging" })).toBeVisible({ timeout: 12_000 });
  await expect(other).toBeFocused();
});

test("one that could not be stopped says it still runs", async ({ page }) => {
  const job = specimen(page, "Longer than usual, not counted, and stopping is refused");
  await job.getByRole("button", { name: "Stop" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Stop releasing" }).click();
  await expect(job.getByRole("button", { name: "Stopping…" })).toBeVisible();
  await expect(job.getByRole("alert")).toContainText("It is still running.");
});

test("problems beyond four are one press away", async ({ page }) => {
  const job = specimen(page, "Done, with problems");
  await expect(job.getByRole("listitem")).toHaveCount(4);
  await job.getByRole("button", { name: "Show all 46" }).click();
  await expect(job.getByRole("listitem")).toHaveCount(46);
});

test("work that ends after the person left is said at the bottom, with a way to it", async ({ page }) => {
  await page.getByRole("button", { name: "Leave a release running" }).click();
  const message = page.locator("[data-slot=toast]");
  await expect(message).toContainText("Version 15 is on staging");
  await message.getByRole("button", { name: "Open staging" }).click();
  await expect(page.getByText("It was pressed")).toBeVisible();
  await expect(message).toHaveCount(0);
});

test("the cursor goes back when the message is closed", async ({ page }) => {
  const opener = page.getByRole("button", { name: "Delete, with Undo" });
  await opener.focus();
  await page.keyboard.press("Enter");
  await page.locator("[data-slot=toast]").getByRole("button", { name: "Undo" }).focus();
  await page.keyboard.press("Enter");
  await expect(page.getByText("It was pressed")).toBeVisible();
  await expect(opener).toBeFocused();
});

test("over a sheet the message is inside it, and can be pressed", async ({ page }) => {
  await page.getByRole("button", { name: "With a sheet open" }).click();
  const sheet = page.getByRole("dialog", { name: "Edit details" });
  await sheet.getByRole("button", { name: "Copy link" }).click();
  await expect(sheet.locator("[data-slot=toast]")).toContainText("Link copied");
  await sheet.getByRole("button", { name: "Close this message" }).click();
  await expect(sheet.locator("[data-slot=toast]")).toHaveCount(0);
  await expect(sheet).toBeVisible();
});

for (const width of [390, 1440]) {
  test(`the message fits at ${width}`, async ({ page }) => {
    await page.setViewportSize({ width, height: 844 });
    await page.getByRole("button", { name: "Delete, with Undo" }).click();
    const box = (await page.locator("[data-slot=toast]").boundingBox())!;
    expect(box.x).toBeGreaterThanOrEqual(0);
    expect(box.x + box.width).toBeLessThanOrEqual(width);
    if (process.env.GALLERY_SHOTS) await page.screenshot({ path: `${process.env.GALLERY_SHOTS}/message-${width}.png` });
  });
}
