import { expect, test, type Page } from "@playwright/test";

import { authenticate } from "../screenshots/helpers/auth";

// Connecting a domain to a site (#3397), and the domains of all sites (#3453),
// against the mock portal.

const PAGE = "/portal/sites/marketing/domains";

async function open(page: Page, path: string) {
  await authenticate(page);
  await page.goto(path);
}

test("a domain is added, and its record is there to copy", async ({ page, context }) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await open(page, PAGE);
  await page.getByRole("button", { name: "Add domain…" }).click();
  const window = page.getByRole("dialog");
  await window.getByLabel(/^Domain/).first().fill("https://Shop.example.com/start");
  await expect(window.getByText("The domain is shop.example.com.")).toBeVisible();
  await page.keyboard.press("Enter");
  await expect(page.getByText("shop.example.com added. Create its DNS record next.")).toBeVisible();
  const added = page.getByRole("listitem", { name: "shop.example.com" });
  await added.getByRole("button", { name: "Copy the value" }).click();
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe("edge.example.net");
});

test("one that another site has is refused at the field", async ({ page }) => {
  await open(page, PAGE);
  await page.getByRole("button", { name: "Add domain…" }).click();
  const window = page.getByRole("dialog");
  await window.getByLabel(/^Domain/).first().fill("stores.example.com");
  await page.keyboard.press("Tab");
  await expect(window.getByText(/store-finder/)).toBeVisible();
  await window.getByRole("button", { name: "Add domain" }).click();
  await expect(window).toBeVisible();
});

test("a check says what it found and what to do next", async ({ page }) => {
  await open(page, PAGE);
  const spring = page.getByRole("listitem", { name: "spring.example.com" });
  await expect(spring).toContainText("the DNS record is missing");
  await spring.getByRole("button", { name: /^Check again/ }).click();
  await expect(spring).toContainText("the certificate is missing");
  await expect(spring).toContainText(/You can check again in \d+ seconds?\./);
});

test("anyone can open a domain only after its name is typed", async ({ page }) => {
  await open(page, PAGE);
  await page.getByRole("button", { name: "Actions for preview.example.com" }).click();
  await page.getByRole("menuitem", { name: "Make public…" }).click();
  const asked = page.getByRole("dialog", { name: "Make preview.example.com public?" });
  await asked.getByRole("button", { name: "Make public" }).click();
  await expect(asked).toBeVisible();
  await asked.getByLabel(/^Type the domain/).fill("preview.example.com");
  await asked.getByRole("button", { name: "Make public" }).click();
  await expect(page.getByText("preview.example.com is now public")).toBeVisible();
});

test("an administrator finds what does not work, and opens it beside the list", async ({ page }) => {
  await open(page, "/portal/admin/domains?f.attention=yes");
  const spring = page.getByRole("link", { name: "spring.example.com" });
  await spring.focus();
  await page.keyboard.press("Enter");
  const panel = page.getByRole("dialog", { name: "spring.example.com" });
  await expect(panel).toContainText("Create the DNS record");
  await expect(page).toHaveURL(/open=spring\.example\.com/);
  await page.keyboard.press("Escape");
  await expect(panel).toHaveCount(0);
  await expect(page).toHaveURL(/f\.attention=yes$/);
});

test("the page fits a phone, and the values to copy are whole", async ({ page }) => {
  await authenticate(page);
  await page.setViewportSize({ width: 390, height: 844 });
  for (const path of [PAGE, "/portal/admin/domains", "/portal/admin/domains?show=addresses"]) {
    await page.goto(path);
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    await expect(page.getByLabel(/^Loading/)).toHaveCount(0);
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth), path).toBeLessThanOrEqual(0);
  }
});
