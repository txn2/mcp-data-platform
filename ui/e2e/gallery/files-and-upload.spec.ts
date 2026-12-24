import { expect, test, type Locator, type Page } from "@playwright/test";

const show = async (page: Page, name: string): Promise<Locator> => {
  await page.goto("/portal/gallery/files-and-upload");
  const box = page.locator(`[data-specimen="${name}"]`);
  await box.scrollIntoViewIfNeeded();
  return box;
};
const file = (name: string, size = 10) => ({ name, mimeType: "application/octet-stream", buffer: Buffer.alloc(size, "a") });

/** Chooses files as a person does, with the browser's own window. */
async function choose(page: Page, box: Locator, files: ReturnType<typeof file>[], button = "Choose files") {
  const opens = page.waitForEvent("filechooser");
  await box.getByRole("button", { name: button }).click();
  await (await opens).setFiles(files);
}

const drag = (at: Locator, type: string, names: string[]) => at.evaluate((el, [kind, list]) => {
  const data = new DataTransfer();
  (list as string[]).forEach((n) => data.items.add(new File(["a"], n)));
  el.dispatchEvent(new DragEvent(kind as string, { bubbles: true, cancelable: true, dataTransfer: data }));
}, [type, names] as const);

test("nothing is sent before a person has seen that a name is taken", async ({ page }) => {
  const box = await show(page, "Nothing chosen");
  await choose(page, box, [file("Store List.csv"), file("new.txt")]);
  await expect(box.getByText("store-list.csv is there already")).toBeVisible();
  await page.waitForTimeout(400);
  await expect(box.getByText("Added")).toHaveCount(0);
  await box.getByRole("button", { name: /^What happens with Store List.csv/ }).click();
  await page.getByRole("menuitemradio", { name: /^Keep both/ }).click();
  await expect(box.getByText("Will be called store-list-2.csv")).toBeVisible();
  await box.getByRole("button", { name: "Upload 2 files" }).click();
  await expect(box.getByText("2 files added.")).toBeFocused();
  await expect(box.getByText("Added as store-list-2.csv")).toBeVisible();
});

test("one answer for every name that is taken", async ({ page }) => {
  const box = await show(page, "Chosen, with names that are taken");
  await box.getByRole("button", { name: "Leave it out for all" }).click();
  await expect(box.getByRole("button", { name: "Leave it out for all" })).toHaveAttribute("aria-pressed", "true");
  await expect(box.getByRole("button", { name: "Upload 3 files" })).toBeVisible();
});

test("one that fails keeps the rest, and is sent again alone", async ({ page }) => {
  const box = await show(page, "One did not arrive");
  await expect(box.getByText("1 could not be uploaded.")).toBeVisible();
  await expect(box.getByText("The connection dropped")).toBeVisible();
  await box.getByRole("button", { name: "Try again" }).click();
  await expect(box.getByText("3 files added, 2 got a new version.")).toBeVisible();
});

test("stopping asks first and says what stays", async ({ page }) => {
  const box = await show(page, "Under way");
  await box.getByRole("button", { name: "Stop the rest" }).click();
  await expect(page.getByRole("alertdialog").or(page.getByRole("dialog"))).toContainText("4 files are already there and stay. 1 file is not uploaded.");
  await page.getByRole("button", { name: "Stop the rest" }).last().click();
  await expect(box.getByText("Stopped, not uploaded")).toBeVisible();
  await expect(box.getByText("1 you stopped.")).toBeVisible();
});

test("the cursor goes to the next file when one is taken off, and all can be put back", async ({ page }) => {
  const box = await show(page, "Chosen, with names that are taken");
  await box.getByRole("button", { name: "Take station-square-front.jpg off the list" }).press("Enter");
  await expect(box.getByRole("button", { name: "Take opening-hours.pdf off the list" })).toBeFocused();
  await box.getByRole("button", { name: "Take all off" }).click();
  await expect(box.getByRole("button", { name: "Choose files" })).toBeFocused();
  await page.getByRole("button", { name: "Undo" }).click();
  await expect(box.getByRole("button", { name: "Upload 4 files" })).toBeVisible();
});

test("files dropped anywhere on the page are taken once, and land in the folder", async ({ page }) => {
  const box = await show(page, "A folder and its files");
  const at = box.getByTestId("folder-page");
  await drag(at, "dragover", ["map.png"]);
  await expect(box.getByText("Let go to add them")).toBeVisible();
  await drag(box.getByText("Let go to add them"), "drop", ["map.png"]);
  await expect(box.getByRole("button", { name: "Take map.png off the list" })).toHaveCount(1);
  await expect(box.getByText("Let go to add them")).toHaveCount(0);
  await box.getByRole("button", { name: "Upload 1 file" }).click();
  await box.getByRole("button", { name: "Show them in the folder" }).click();
  await expect(box.getByRole("button", { name: "Open map.png" })).toBeVisible();
});

test("a long part is folded, and what is refused never goes", async ({ page }) => {
  const box = await show(page, "200 files");
  await expect(box.getByRole("listitem")).toHaveCount(8);
  await box.getByRole("button", { name: "Show all 200" }).click();
  await expect(box.getByRole("listitem")).toHaveCount(200);
  const form = await show(page, "Photos on a form");
  await expect(form.getByText("Only photos and PDF files can be added here. This file will be skipped.")).toBeVisible();
  await expect(form.getByRole("button", { name: "Send with 2 files" })).toBeVisible();
});

test("one file: only the first is taken, and the cursor stays on the field", async ({ page }) => {
  const box = await show(page, "One file: nothing chosen");
  await drag(box.locator('[data-slot="upload-area"]'), "drop", ["a.pem", "b.pem"]);
  await expect(box.getByText("Only the first file was taken.")).toBeVisible();
  await box.getByRole("button", { name: "Take a.pem off the list" }).click();
  await expect(box.getByRole("button", { name: "Choose a file" })).toBeFocused();
});

test("a phone offers its camera and photos on a form, and nothing to drop on", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const box = await show(page, "A form with nothing chosen");
  await expect(box.getByRole("button", { name: "Take a photo" })).toBeVisible();
  await expect(box.locator("input[capture]")).toHaveAttribute("accept", "image/*");
  await expect(box.getByText("Drop files here, or")).toHaveCount(0);
});
