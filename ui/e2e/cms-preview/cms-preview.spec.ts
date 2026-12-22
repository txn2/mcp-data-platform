import { expect, test } from "@playwright/test";
import { readFileSync } from "fs";
import path from "path";

// The editor is served at the address its scripts load from, and the site's
// address the preview names (https://www.example.com in the guide) answers
// with the stylesheet the site published.
const dir = process.env["CMS_PREVIEW_DIR"] ?? "";
const file = (name: string) => readFileSync(path.join(dir, name), "utf8");
const types: Record<string, string> = { html: "text/html", js: "text/javascript", css: "text/css" };

test.beforeEach(async ({ page }) => {
  test.skip(!dir, "run by test/acceptance/issue_3254_test.go");
  await page.route("https://editor.example.com/**", (route) => {
    const name = new URL(route.request().url()).pathname.slice(1) || "index.html";
    return route.fulfill({ body: file(name), contentType: types[name.split(".").pop() ?? "html"] });
  });
  await page.route("https://www.example.com/site.css", (route) =>
    route.fulfill({ body: file("site.css"), contentType: "text/css" }),
  );
  await page.goto("https://editor.example.com/");
});

test("the preview shows what is typed, in the site's published styles", async ({ page }) => {
  await page.locator('input[name="title"]').fill("Harbor opens");
  await page.locator('input[name="author"]').fill("Pat");
  await page.locator('textarea[name="body"]').fill("<p>Ferries run hourly.</p>");
  const frame = page.frameLocator("#preview");
  await expect(frame.locator("h1")).toHaveText("Harbor opens");
  await expect(frame.locator("p", { hasText: "Ferries run hourly." })).toBeVisible();
  await expect(frame.locator("h1")).toHaveCSS("color", "rgb(0, 128, 0)");

  await page.locator('input[name="title"]').fill("Harbor reopens");
  await expect(frame.locator("h1")).toHaveText("Harbor reopens");
});

test("a script typed into the record runs nothing", async ({ page }) => {
  const dialogs: string[] = [];
  page.on("dialog", (d) => {
    dialogs.push(d.message());
    void d.dismiss();
  });
  await page.locator('input[name="title"]').fill("<script>alert(1)</script>Title");
  await page.locator('textarea[name="body"]').fill("<script>alert(2)</script><p>Body</p>");
  const frame = page.frameLocator("#preview");
  await expect(frame.locator("h1")).toHaveText("<script>alert(1)</script>Title");
  await expect(frame.locator("p", { hasText: "Body" })).toBeVisible();
  // The frame is sandboxed with no permission, so its document runs no script:
  // the typed script is text in the heading and an inert element in the body.
  await expect(frame.locator("script")).toHaveCount(1);
  expect(dialogs).toEqual([]);
});
