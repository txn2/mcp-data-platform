import { expect, test } from "@playwright/test";

test.beforeEach(async ({ page }) => {
  await page.goto("/portal/gallery/drawers");
  await page.getByRole("heading", { name: "Detail drawers" }).waitFor();
});

const rows = "All activity";

test("why it failed comes before what was sent, and that before who", async ({ page }) => {
  await page.getByRole("list", { name: rows }).getByRole("button").first().click();
  const drawer = page.getByRole("dialog", { name: "Run a query, Warehouse" });
  const tops = [];
  for (const text of ["Why it failed", "What was sent", "About this call"]) tops.push((await drawer.getByText(text, { exact: true }).boundingBox())!.y);
  expect(tops).toEqual([...tops].sort((a, b) => a - b));
  await expect(drawer.getByText("Record", { exact: true })).toBeHidden();
  await drawer.getByRole("button", { name: "Show technical details" }).click();
  await expect(drawer.getByText("Record", { exact: true })).toBeVisible();
});

test("the list is gone through without closing, and closing goes back to the row", async ({ page }) => {
  const opener = page.getByRole("list", { name: rows }).getByRole("button").first();
  await opener.click();
  const drawer = page.getByRole("dialog");
  await expect(drawer.getByRole("button", { name: "Previous" })).toHaveAttribute("aria-disabled", "true");
  await drawer.getByText("JSON", { exact: true }).click();
  await expect(drawer.getByRole("region", { name: "What was sent" }).last()).toContainText('"limit": 100');
  await page.keyboard.press("j");
  await expect(drawer.getByRole("heading", { name: "Save an asset" })).toBeVisible();
  await expect(drawer.getByText("2 of 8")).toBeVisible();
  await expect(drawer.getByRole("radio", { name: "JSON" })).toBeChecked();
  await drawer.getByRole("button", { name: "Next" }).click();
  await expect(drawer.getByText("3 of 8")).toBeVisible();
  await page.keyboard.press("k");
  await page.keyboard.press("k");
  await page.keyboard.press("k");
  await expect(drawer.getByText("1 of 8")).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(drawer).toBeHidden();
  await expect(opener).toBeFocused();
});

test("long reasons and long requests start short", async ({ page }) => {
  await page.getByRole("list", { name: rows }).getByRole("button").nth(4).click();
  const drawer = page.getByRole("dialog");
  await expect(drawer.getByText("at step 7:")).toBeVisible();
  await expect(drawer.getByText("at step 8:")).toBeHidden();
  await drawer.getByRole("button", { name: "Show all 200 lines" }).click();
  await expect(drawer.getByText("at step 199:")).toBeVisible();
  await expect(drawer.getByRole("button", { name: "Show all 5,004 lines" })).toBeVisible();
  await expect(drawer.getByRole("radio")).toHaveCount(0);
});

test("a press on the page behind closes what is only read, and nothing that holds text", async ({ page }) => {
  await page.getByRole("list", { name: rows }).getByRole("button").nth(1).click();
  await page.mouse.click(20, 400);
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await page.getByRole("button", { name: "Something to fill in" }).click();
  await page.getByLabel("Note").fill("Checked");
  await page.mouse.click(20, 400);
  await expect(page.getByLabel("Note")).toHaveValue("Checked");
});

for (const width of [390, 1440]) {
  for (const n of [0, 2, 4, 7]) {
    test(`record ${n} open at ${width} fits`, async ({ page }) => {
      if (n === 2) await page.getByRole("button", { name: "Dark", exact: true }).click();
      await page.setViewportSize({ width, height: 844 });
      await page.getByRole("list", { name: rows }).getByRole("button").nth(n).click();
      const drawer = page.getByRole("dialog");
      const box = (await drawer.boundingBox())!;
      expect(box.x).toBeGreaterThanOrEqual(0);
      expect(box.x + box.width).toBeLessThanOrEqual(width);
      expect(await drawer.evaluate((el) => [el, ...el.querySelectorAll("[data-slot=sheet-body]")].every((e) => e.scrollWidth <= e.clientWidth))).toBe(true);
      const close = drawer.getByRole("button", { name: "Close" }).last();
      await expect(close).toBeInViewport({ ratio: 1 });
      if (process.env.GALLERY_SHOTS) await page.screenshot({ path: `${process.env.GALLERY_SHOTS}/drawer-${n}-${width}.png` });
    });
  }
}
