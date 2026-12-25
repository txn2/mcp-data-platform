import { expect, test } from "@playwright/test";
import { failing, fitsPhone, openAdmin } from "./helpers/access";
import { authenticate } from "../screenshots/helpers/auth";

// Connections (#3461 to #3478): what works, what needs a look, and adding one.

const old = [
  ["?kind=api&name=shop", "shop", "/admin/connections/api/shop"],
  ["?kind=graphql&name=crm", "crm", "/admin/connections/graphql/crm"],
  ["?kind=api&name=shop&rules=open", "shop", "/admin/connections/api/shop/enrichment"],
] as const;

for (const [address, name, now] of old) {
  test(`the old address ${address} opens the page of the connection`, async ({ page }) => {
    await authenticate(page);
    await page.goto(`/portal/admin/connections${address}`);
    await expect(page.getByRole("heading", { name, level: 1 })).toBeVisible();
    await expect(page).toHaveURL(new RegExp(`${now}$`));
  });
}

test("a new connection is tried with what is typed, and added", async ({ page }) => {
  await openAdmin(page, "connections", "Connections");
  await page.getByRole("button", { name: "Add a connection" }).click();
  await page.getByRole("button", { name: /^Trino/ }).click();
  await page.getByLabel(/^Host/).fill("https://lake.example.com:8443/ui");
  await page.getByRole("button", { name: "Use “lake”" }).click();
  await page.getByLabel(/^User/).first().fill("portal");
  await page.getByRole("button", { name: "Check", exact: true }).click();
  await expect(page.getByText(/3 catalogs found/)).toBeVisible();
  await page.getByRole("button", { name: "Add connection", exact: true }).click();
  await expect(page.getByText("“lake” is added")).toBeVisible();
});

test("a stored secret is never on the page, and a new address asks for it again", async ({ page }) => {
  await openAdmin(page, "connections/trino/warehouse/edit", "warehouse");
  expect(await page.content()).not.toContain("[REDACTED]");
  await page.getByLabel(/^(Address|Server|Host)/).first().fill("other.example.com");
  await expect(page.getByText(/enter (it|the password) again|again, because/i).first()).toBeVisible();
});

test("leaving the editor with a change asks first, by keyboard", async ({ page }) => {
  await openAdmin(page, "connections/s3/reports/edit", "reports");
  const text = page.getByLabel(/^Description/);
  await text.fill("Finished reports.");
  await page.getByRole("button", { name: "Cancel", exact: true }).press("Enter");
  const asked = page.getByRole("dialog");
  await expect(asked).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(text).toHaveValue("Finished reports.");
});

test("a change that was not saved keeps what was typed", async ({ page }) => {
  await failing(page, "PUT", "/connection-instances/");
  await openAdmin(page, "connections/s3/reports/edit", "reports");
  await page.getByLabel(/^Description/).fill("Finished reports.");
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await expect(page.getByText(/the database did not answer/)).toBeVisible();
  await expect(page.getByLabel(/^Description/)).toHaveValue("Finished reports.");
});

test("a newer version than the one that was read is shown, and not approved by the word given before", async ({ page }) => {
  await openAdmin(page, "connections/api/shop/handlers?mock=newer", "shop");
  await page.getByRole("button", { name: "Approve version 4…" }).click();
  await page.getByRole("button", { name: "Approve", exact: true }).click();
  await expect(page.getByText(/There is a version 5 now, and you read version 4/)).toBeVisible();
  await expect(page.getByRole("heading", { name: "What version 5 changed" })).toBeVisible();
  await page.getByRole("button", { name: "Approve version 5" }).click();
  await expect(page.getByText(/^Version 5 is approved/)).toBeVisible();
});

test("the list and one connection fit a phone", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await openAdmin(page, "connections", "Connections");
  await fitsPhone(page);
  await page.goto("/portal/admin/connections/api/shop");
  await expect(page.getByRole("heading", { name: "shop", level: 1 })).toBeVisible();
  await fitsPhone(page);
});
