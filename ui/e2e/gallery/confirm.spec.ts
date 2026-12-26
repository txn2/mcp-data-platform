import { expect, test } from "@playwright/test";

test.beforeEach(async ({ page }) => {
  await page.goto("/portal/gallery/confirm");
  await page.getByRole("heading", { name: "Confirmation and help" }).waitFor();
});

test("a stray Enter changes nothing, and the cursor goes back", async ({ page }) => {
  const opener = page.getByRole("button", { name: "Delete a collection" });
  await opener.click();
  const question = page.getByRole("dialog", { name: "Delete “Store reports”?" });
  await expect(question.getByRole("button", { name: "Cancel" })).toBeFocused();
  await page.mouse.click(5, 5);
  await expect(question).toBeVisible();
  await page.keyboard.press("Enter");
  await expect(question).toBeHidden();
  await expect(opener).toBeFocused();
});

test("it stays while it runs and says why it failed", async ({ page }) => {
  await page.getByRole("button", { name: "Delete, refused" }).click();
  const question = page.getByRole("dialog");
  await question.getByRole("button", { name: "Delete collection" }).click();
  await expect(question.getByRole("button", { name: "Deleting…" })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(question).toBeVisible();
  await expect(question.getByRole("alert")).toContainText("The collection could not be deleted");
  await expect(question.getByRole("button", { name: "Try again" })).toBeFocused();
});

test("gone for good needs the name, and Enter works once it matches", async ({ page }) => {
  await page.getByRole("button", { name: "Delete a connection" }).click();
  const question = page.getByRole("dialog");
  const act = question.getByRole("button", { name: "Delete connection" });
  await expect(question.getByRole("textbox")).toBeFocused();
  await page.keyboard.type("store repo");
  await page.keyboard.press("Enter");
  await expect(act).toBeDisabled();
  await page.keyboard.type("rts");
  await expect(act).toBeEnabled();
  await page.keyboard.press("Enter");
  await expect(question).toBeHidden();
});

test("on a phone the safe answer is the lowest", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 800 });
  for (const [opener, safe, act] of [["Delete a collection", "Cancel", "Delete collection"], ["Leave", "Keep editing", "Leave"]] as const) {
    await page.getByRole("button", { name: opener, exact: true }).click();
    const question = page.getByRole("dialog");
    const low = (await question.getByRole("button", { name: safe }).boundingBox())!;
    const high = (await question.getByRole("button", { name: act, exact: true }).boundingBox())!;
    expect(low.y).toBeGreaterThan(high.y);
    expect(low.height).toBeGreaterThanOrEqual(44);
    await question.getByRole("button", { name: safe }).click();
  }
});

test("a used name is refused in the field, and typed text is not lost", async ({ page }) => {
  await page.getByRole("button", { name: "Rename" }).click();
  const dialog = page.getByRole("dialog", { name: "Rename collection" });
  await dialog.getByLabel("Name").fill("Returns by region");
  await page.keyboard.press("Enter");
  await expect(dialog.getByRole("alert")).toContainText("already have a collection called Returns by region");
  await page.keyboard.press("Escape");
  await page.getByRole("alertdialog", { name: "Discard your changes?" }).getByRole("button", { name: "Keep editing" }).click();
  await expect(dialog.getByLabel("Name")).toHaveValue("Returns by region");
});

test("long help lists its parts, and a press behind closes it", async ({ page }) => {
  await page.getByRole("button", { name: "Long help" }).click();
  const help = page.getByRole("dialog", { name: "How sharing works" });
  await help.getByRole("navigation", { name: "In this help" }).getByRole("button", { name: "Stopping" }).click();
  await expect(help.getByRole("heading", { name: "Stopping" })).toBeFocused();
  await page.mouse.click(5, 5);
  await expect(help).toBeHidden();
});

for (const width of [390, 1440]) {
  for (const opener of ["Delete a collection", "Delete a connection", "Delete, 240 affected", "Not possible", "Rename", "Long help"]) {
    test(`${opener} open at ${width} fits`, async ({ page }) => {
      await page.setViewportSize({ width, height: 800 });
      if (opener === "Not possible") await page.getByRole("button", { name: "Dark", exact: true }).click();
      await page.getByRole("button", { name: opener, exact: true }).click();
      const box = (await page.getByRole("dialog").boundingBox())!;
      expect(box.x).toBeGreaterThanOrEqual(0);
      expect(box.x + box.width).toBeLessThanOrEqual(width);
      expect(box.y).toBeGreaterThanOrEqual(0);
      expect(box.y + box.height).toBeLessThanOrEqual(800);
      if (process.env.GALLERY_SHOTS) await page.screenshot({ path: `${process.env.GALLERY_SHOTS}/confirm-${opener.replace(/\W+/g, "-")}-${width}.png` });
    });
  }
}
