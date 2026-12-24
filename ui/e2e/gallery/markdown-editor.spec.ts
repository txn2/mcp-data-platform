import { expect, test, type Page } from "@playwright/test";

const part = (page: Page, name: string) => page.locator(`[data-specimen="${name}"]`);
const shots = process.env.GALLERY_SHOTS;
const shoot = async (page: Page, name: string, file: string) => {
  if (shots) await part(page, name).screenshot({ path: `${shots}/${file}.png` });
};

test.beforeEach(({ page }) => page.goto("/portal/gallery/markdown-editor"));

test("it opens on Write, and Side by side shows what people will see", async ({ page }) => {
  const place = part(page, "A page");
  await expect(place.getByRole("radio", { name: "Write" })).toBeChecked();
  await expect(place.getByRole("region", { name: "Preview" })).toHaveCount(0);
  await place.getByText("Side by side").click();
  await expect(place.getByRole("region", { name: "Preview" }).getByRole("table")).toBeVisible();
  const [text, preview] = await Promise.all([place.getByRole("textbox").boundingBox(), place.getByRole("region").boundingBox()]);
  expect(Math.abs((text?.width ?? 0) - (preview?.width ?? 0))).toBeLessThan(24);
  await shoot(page, "A page", "md-both");
});

test("the buttons and shortcuts write the marks, and lists continue", async ({ page }) => {
  const place = part(page, "Empty");
  const text = place.getByRole("textbox", { name: "Section description" });
  await text.click();
  await page.keyboard.press("ControlOrMeta+b");
  await page.keyboard.type("Closed");
  await page.keyboard.press("ControlOrMeta+b");
  await page.keyboard.type(" stores");
  await page.keyboard.press("Enter");
  await place.getByRole("button", { name: "Bullet list" }).click();
  await expect(text).toBeFocused();
  await page.keyboard.type("North");
  await page.keyboard.press("Enter");
  await page.keyboard.type("South");
  await expect(place.locator(".cm-line")).toHaveText(["**Closed** stores", "- North", "- South"]);
  await page.keyboard.press("Enter");
  await page.keyboard.press("Enter");
  await page.keyboard.type("End");
  await expect(place.locator(".cm-line")).toHaveText(["**Closed** stores", "- North", "- South", "End"]);
});

test("Tab moves on: it never stays in the text", async ({ page }) => {
  const place = part(page, "A page");
  await place.getByRole("textbox").click();
  await page.keyboard.type("x");
  await page.keyboard.press("Tab");
  await expect(place.getByRole("textbox")).not.toBeFocused();
  await page.keyboard.press("Shift+Tab");
  await page.keyboard.press("Shift+Tab");
  await expect(place.getByRole("button", { name: "Bold" })).toBeFocused();
  await page.keyboard.press("ArrowRight");
  await expect(place.getByRole("button", { name: "Italic" })).toBeFocused();
});

test("the place in a long text is kept while the preview shows", async ({ page }) => {
  const place = part(page, "Many");
  await place.getByRole("textbox").click();
  await page.keyboard.press("ControlOrMeta+End");
  await page.keyboard.type(" The very end.");
  await expect(place.getByText("The very end.")).toBeInViewport();
  await place.getByText("Preview").click();
  await place.getByText("Write", { exact: true }).click();
  await expect(place.locator(".cm-line", { hasText: "The very end." })).toBeInViewport();
});

test("a link is found with the keyboard, and the cursor goes back to the text", async ({ page }) => {
  const place = part(page, "A page");
  const text = place.getByRole("textbox");
  await text.click();
  await page.keyboard.press("ControlOrMeta+End");
  await page.keyboard.type(" See");
  await page.keyboard.press("ControlOrMeta+k");
  const dialog = page.getByRole("dialog", { name: "Add a link" });
  await expect(dialog.getByRole("searchbox", { name: "What should it open?" })).toBeFocused();
  await expect(dialog.getByText("Used recently")).toBeVisible();
  if (shots) await page.screenshot({ path: `${shots}/md-link.png` });
  await page.keyboard.press("ArrowDown");
  await page.keyboard.press("ArrowDown");
  await expect(dialog.getByRole("button", { name: "Returns by region" })).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(dialog.getByRole("textbox", { name: /Words to show/ })).toBeFocused();
  await expect(dialog.getByText("People who cannot open this item see its name, but not what is in it.")).toBeVisible();
  await page.keyboard.press("Enter");
  await expect(dialog).toHaveCount(0);
  await expect(text).toBeFocused();
  await expect(place.locator(".cm-line").last()).toHaveText("> Ask the sales team before changing the totals. See [Returns by region](mcp:asset:a2)");
});

test("the portal is searched, and a web address is taken as it is", async ({ page }) => {
  // The mocked server does not answer a search of assets.
  await page.addInitScript(() => {
    const real = window.fetch;
    window.fetch = (input, init) => (String(input).includes("/assets/search") ? Promise.resolve(Response.json({ data: [], total: 0 })) : real(input, init));
  });
  await page.reload();
  const place = part(page, "A page");
  await place.getByRole("button", { name: "Link" }).click();
  const dialog = page.getByRole("dialog", { name: "Add a link" });
  await page.keyboard.type("sales");
  await expect(dialog.getByRole("button", { name: /sales/i }).first()).toBeVisible();
  if (shots) await page.screenshot({ path: `${shots}/md-found.png` });
  await dialog.getByRole("searchbox").fill("warehouse robots");
  await expect(dialog.getByText(/Nothing in the portal matches/)).toBeVisible();
  await dialog.getByRole("searchbox").fill("https://example.com/returns");
  await expect(dialog.getByText("Opens the web page https://example.com/returns")).toBeVisible();
  // The first Escape empties the search, the next one closes the window.
  await page.keyboard.press("Escape");
  await expect(dialog.getByRole("searchbox")).toHaveValue("");
  await page.keyboard.press("Escape");
  await expect(dialog).toHaveCount(0);
  await expect(place.getByRole("button", { name: "Link" })).toBeFocused();
});

test("over the limit it says how much to cut, and Save is off", async ({ page }) => {
  const place = part(page, "Over the limit");
  await expect(place.getByText("144 characters over the limit of 1,000")).toBeVisible();
  await expect(place.getByRole("button", { name: "Save" })).toBeDisabled();
  await expect(place.getByText("Cut 144 characters to save.")).toBeVisible();
  await shoot(page, "Over the limit", "md-over");
});

test("saving with the keyboard leaves the cursor in the text", async ({ page }) => {
  const place = part(page, "Could not save");
  await expect(place.getByText("Unsaved changes")).toBeVisible();
  await place.getByRole("textbox").click();
  await page.keyboard.press("ControlOrMeta+s");
  await expect(place.getByRole("status").filter({ hasText: /^Saved$/ })).toBeVisible();
  await expect(place.getByRole("textbox")).toBeFocused();
});

test.describe("on a phone", () => {
  test.use({ viewport: { width: 390, height: 844 } });
  test("the tools are below the text, and there is no Side by side", async ({ page }) => {
    const place = part(page, "A page");
    await expect(place.getByText("Side by side")).toHaveCount(0);
    const [text, tools] = await Promise.all([place.getByRole("textbox").boundingBox(), place.getByRole("toolbar").boundingBox()]);
    expect(tools?.y ?? 0).toBeGreaterThan(text?.y ?? 0);
    await place.getByRole("button", { name: "Dividing line" }).click();
    await expect(place.locator(".cm-line", { hasText: /^---$/ })).toHaveCount(1);
    await place.getByRole("button", { name: "Link" }).click();
    if (shots) await page.screenshot({ path: `${shots}/md-link-phone.png` });
  });
});
