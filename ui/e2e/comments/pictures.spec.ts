import { expect, test } from "@playwright/test";
import { followRequests } from "../idle";
import { given, signIn } from "../signIn";

// Pictures in the text of a work item or an epic, and files that came with a
// comment, as a Member reads them (#3755). COMMENTS_ITEM is the address of the
// item or epic; test/acceptance makes it and runs one case at a time.

test("the text's picture is drawn at its place, and nothing is asked of another host", async ({ page, baseURL }) => {
  const own = new URL(baseURL!).host;
  const elsewhere: string[] = [];
  page.on("request", (r) => { const at = new URL(r.url()); if (/^https?:$/.test(at.protocol) && at.host !== own) elsewhere.push(r.url()); });
  const quiet = followRequests(page);
  await signIn(page);
  await page.goto(given("COMMENTS_ITEM"));
  const text = page.getByRole("region", { name: "Description" });
  const picture = text.getByRole("img", { name: "The till" });
  await expect(picture).toBeVisible();
  await expect.poll(() => picture.evaluate((i: HTMLImageElement) => i.naturalWidth)).toBeGreaterThan(0);
  await expect(text.getByRole("link", { name: "Open The till" })).toHaveAttribute("href", /\/resources\/[\w-]+$/);
  await expect(text.getByRole("button", { name: "Load the picture from pictures.example.com: Elsewhere" })).toBeVisible();
  await quiet();
  expect(elsewhere).toEqual([]);

  // The preview of the editor draws the same.
  await text.getByRole("button", { name: "Edit" }).click();
  await page.getByRole("radiogroup", { name: "View" }).getByText("Preview", { exact: true }).click();
  await expect(page.getByRole("region", { name: "Preview" }).getByRole("img", { name: "The till" })).toBeVisible();
  expect(elsewhere).toEqual([]);
});

test("a picture the reader may not open is its words", async ({ page }) => {
  await signIn(page);
  await page.goto(given("COMMENTS_ITEM"));
  const text = page.getByRole("region", { name: "Description" });
  await expect(text).toContainText("See the drawer of the till first.");
  await expect(text.getByRole("img")).toHaveCount(0);
  await expect(text.getByRole("link")).toHaveCount(0);
});

test("an attached picture is drawn by its type, and a PDF is a link", async ({ page }) => {
  await signIn(page);
  await page.goto(given("COMMENTS_ITEM"));
  const files = page.getByRole("region", { name: "Discussion" }).getByRole("list", { name: "Files" });
  const plan = files.getByRole("img", { name: "Shelf plan" });
  await expect(plan).toBeVisible();
  await expect.poll(() => plan.evaluate((i: HTMLImageElement) => i.naturalWidth)).toBeGreaterThan(0);
  await expect(files.getByRole("link", { name: "Open Costs.pdf" })).toBeVisible();
  await expect(files.getByRole("img", { name: "Costs.pdf" })).toHaveCount(0);
});
