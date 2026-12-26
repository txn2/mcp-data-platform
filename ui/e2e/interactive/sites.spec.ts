import { expect, test, type Page } from "@playwright/test";
import { strToU8, zipSync } from "fflate";

import { authenticate } from "../screenshots/helpers/auth";

// The list of sites and a new one (#3378, #3379), and a site's own pages
// (#3380 to #3398), against the mock portal's "marketing".

const SITE = "/portal/sites/marketing";

async function open(page: Page, path: string) {
  await authenticate(page);
  await page.goto(path);
}

const sideways = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);

test("every page of the section is a page the portal knows, and one it has not is only that", async ({ page }) => {
  await open(page, "/portal/sites");
  for (const path of ["", "/marketing", "/marketing/access", "/marketing/releases/12", "/marketing/files", "/marketing/media", "/marketing/file/index.html", "/marketing/newfile/about-us.html"]) {
    await page.goto(`/portal/sites${path}`);
    await expect(page.getByRole("heading", { level: 1 })).toHaveCount(1);
    await expect(page.getByText("There is no page at this address")).toHaveCount(0);
  }
  await page.goto(`${SITE}/nope`);
  await expect(page.getByText("There is no page at this address")).toBeVisible();
  await expect(page.getByRole("tab", { name: "Environments" })).toHaveCount(0);
});

test("the list says what needs attention, opens a site from the keyboard, and keeps the choice in its address", async ({ page }) => {
  await open(page, "/portal/sites");
  await page.getByRole("button", { name: /^Needs attention \d+$/ }).click();
  await expect(page).toHaveURL(/f\.attention=yes/);
  await page.reload();
  const marketing = page.getByRole("link", { name: "marketing", exact: true });
  await expect(marketing).toBeVisible();
  await expect(page.getByRole("link", { name: "careers", exact: true })).toHaveCount(0);
  await marketing.focus();
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(/\/portal\/sites\/marketing$/);
  await page.goBack();
  await expect(page).toHaveURL(/f\.attention=yes/);
});

test("an address of a project from before still opens its sites", async ({ page }) => {
  await open(page, "/portal/sites?project=prj_acme");
  await expect(page).toHaveURL(/sites\?f\.project=prj_acme$/);
});

test("the web address of a site opens beside the portal", async ({ page }) => {
  await open(page, "/portal/sites?q=store-finder");
  const address = page.getByRole("link", { name: /^stores\.example\.com/ }).first();
  await expect(address).toHaveAttribute("href", /^https:\/\/stores\.example\.com/);
  await expect(address).toHaveAttribute("target", "_blank");
  await expect(address).toHaveAttribute("rel", /noopener/);
});

test("a new site shows its address before it is made, refuses a name of two characters, and opens", async ({ page }) => {
  await open(page, "/portal/sites");
  await page.getByRole("button", { name: "New site" }).click();
  const window = page.getByRole("dialog", { name: "New site" });
  const name = window.getByLabel(/^Name/);
  await name.fill("ab");
  await window.getByRole("button", { name: "Create site" }).click();
  await expect(window.getByText("A name cannot have two characters. Use one, or three and more.")).toBeVisible();
  await name.fill("Harbor events");
  await expect(window.getByText(/^harbor-events\./).first()).toBeVisible();
  await window.getByRole("button", { name: "Create site" }).click();
  await expect(page).toHaveURL(/\/portal\/sites\/harbor-events$/);
  await expect(page.getByText("Publish files from your computer")).toBeVisible();
});

test("files from a computer go to dev, then to the next environment, and prod goes back", async ({ page }) => {
  await open(page, SITE);
  await page.getByRole("button", { name: "Publish files…" }).click();
  const publish = page.getByRole("dialog", { name: "Publish files to dev" });
  const zip = Buffer.from(zipSync({ "site/index.html": strToU8("<h1>New</h1>") }));
  const chooser = page.waitForEvent("filechooser");
  await publish.getByRole("button", { name: "Choose a .zip file" }).click();
  await (await chooser).setFiles({ name: "site.zip", mimeType: "application/zip", buffer: zip });
  await expect(publish.getByText(/^Compared with release 42: 1 file changed/)).toBeVisible();
  await publish.getByRole("button", { name: "Publish to dev" }).click();
  await expect(publish.getByText("Release 43 is in dev")).toBeVisible({ timeout: 20_000 });
  await publish.getByRole("button", { name: "Promote to stage…" }).click();
  const promote = page.getByRole("dialog", { name: "Promote release 43 to stage?" });
  await expect(promote.getByRole("img", { name: "The start page afterwards" })).toBeVisible();
  await promote.getByRole("button", { name: "Promote to stage" }).click();
  await expect(page.getByText("stage has release 43")).toBeVisible();
  await page.getByRole("button", { name: "Undo" }).click();
  await expect(page.getByRole("button", { name: "Promote release 43 to stage…" })).toBeVisible();
});

test("a release that waits for approval says so, and is not online", async ({ page }) => {
  await open(page, "/portal/sites/supplier-portal");
  await expect(page.getByText(/waits for approval before it goes to prod/)).toBeVisible();
  await expect(page.getByRole("listitem").filter({ has: page.getByRole("heading", { name: "prod", exact: true }) })).toContainText("Release 8");
});

test("a file is changed as text, and leaving with unsaved words is asked about", async ({ page }) => {
  await open(page, `${SITE}/file/index.html`);
  await page.locator(".cm-content").click();
  await page.keyboard.press("ControlOrMeta+End");
  await page.keyboard.type("\n<!-- one more line -->");
  await page.getByRole("button", { name: "Back to marketing" }).or(page.getByRole("button", { name: "Files" })).first().click();
  await page.getByRole("dialog", { name: "Leave without saving?" }).getByRole("button", { name: "Stay here" }).click();
  await expect(page.locator(".cm-content")).toContainText("one more line");
  await page.locator(".cm-content").focus();
  await page.keyboard.press("ControlOrMeta+s");
  await page.getByRole("dialog").getByRole("button", { name: "Save", exact: true }).click();
  await expect(page.getByText("Release 43 is saved. dev shows the change.")).toBeVisible();
});

test("a release never shows its pages as pages of the portal", async ({ page }) => {
  await open(page, `${SITE}/releases/42`);
  await expect(page.getByText("3 files are different")).toBeVisible();
  await expect(page.locator("iframe")).toHaveCount(0);
  await page.goto(`${SITE}/releases/42/file/index.html`);
  await expect(page.locator(".cm-content")).toContainText("<!doctype html>", { ignoreCase: true });
  for (const frame of await page.locator("iframe").all()) await expect(frame).toHaveAttribute("sandbox", "");
});

test("access is given to one environment, and taken away after a question", async ({ page }) => {
  await open(page, `${SITE}/access`);
  await page.getByRole("button", { name: "Share…" }).click();
  const share = page.getByRole("dialog");
  await share.getByRole("combobox", { name: /^People and personas/ }).fill("marcus");
  await page.getByRole("option", { name: /Marcus Johnson/ }).click();
  await share.getByRole("button", { name: "Share", exact: true }).click();
  await expect(page.getByText("Shared with Marcus Johnson. An email was sent")).toBeVisible();
  await page.getByRole("button", { name: "More for Marcus Johnson" }).click();
  await page.getByRole("menuitem", { name: "Remove access…" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Remove access" }).click();
  await expect(page.getByRole("button", { name: "More for Marcus Johnson" })).toHaveCount(0);
});

test("a branch is brought up to date and released into dev", async ({ page }) => {
  await open(page, "/portal/sites/marketing-new-look/release");
  await page.getByRole("button", { name: /^Copy 2 files here/ }).click();
  await expect(page.getByRole("heading", { name: /2 files changed in marketing/ })).toBeVisible();
  await page.getByRole("button", { name: "Release into marketing…" }).click();
  const asked = page.getByRole("dialog", { name: "Release into marketing" });
  await expect(asked).toContainText("Still open: 2 files from step 1 and 2 pages from step 2.");
  await asked.getByRole("button", { name: "Release", exact: true }).click();
  await expect(page.getByRole("dialog", { name: "Release 43 is in dev of marketing" })).toBeVisible();
});

test("nothing scrolls sideways on a phone", async ({ page }) => {
  await authenticate(page);
  await page.setViewportSize({ width: 390, height: 844 });
  for (const path of ["", "/marketing", "/marketing/files", "/marketing/releases", "/marketing/releases/42", "/marketing/access", "/marketing/domains", "/marketing/traffic", "/marketing/history", "/marketing-new-look/release"]) {
    await page.goto(`/portal/sites${path}`);
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    await expect(page.getByLabel(/^Loading/)).toHaveCount(0);
    expect(await sideways(page), `${path || "the list"} scrolls sideways`).toBeLessThanOrEqual(0);
  }
});
