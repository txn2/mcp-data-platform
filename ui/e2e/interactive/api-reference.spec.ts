import { expect, test } from "@playwright/test";

import { authenticate } from "../screenshots/helpers/auth";

// The operations of the portal itself (#3460), for people who write programs.

const REFERENCE = "/portal/admin/api-reference";

test("an operation is found, copied and tried, and Back returns to the search", async ({ page }) => {
  await authenticate(page);
  await page.goto(REFERENCE);
  await expect(page.getByRole("heading", { name: "Get started" })).toBeVisible();
  const list = page.getByRole("region", { name: "Operations" });
  await list.getByRole("searchbox").fill("revoke");
  await list.getByRole("link", { name: /Revoke one of my API keys/ }).click();
  await expect(page).toHaveURL(new RegExp(`${REFERENCE}/delete\\.portal\\.api-keys\\._name\\?q=revoke$`));
  await expect(page.locator("pre", { hasText: "curl" })).toContainText('-H "X-API-Key: $MCP_API_KEY"');
  await page.getByRole("button", { name: "Try it…" }).click();
  const sheet = page.getByRole("dialog", { name: "Try it" });
  await expect(sheet).toContainText("This changes real data in this portal.");
  await expect(sheet).toContainText("It cannot be undone in the portal.");
  await sheet.getByRole("button", { name: "Cancel" }).click();
  await page.goBack();
  await expect(page).toHaveURL(new RegExp(`${REFERENCE}\\?q=revoke$`));
});

test("the list goes to the operation that a link opens", async ({ page }) => {
  await authenticate(page);
  await page.goto(`${REFERENCE}/get.portal.tables.list`);
  const row = page.getByRole("region", { name: "Operations" }).locator("[aria-current=true][data-operation]");
  await expect(row).toBeInViewport({ ratio: 1 });
  await expect(row).toContainText("List tables");
});

test("the addresses of the page before still open", async ({ page }) => {
  await authenticate(page);
  await page.goto(`${REFERENCE}/gateway/paths/~1gateway~1{connection}~1invoke/post`);
  await expect(page.getByRole("heading", { name: "Call an upstream connection through the API gateway" })).toBeVisible();
  await expect(page.getByRole("link", { name: "Try it in APIs" })).toBeVisible();
  await page.goto(`${REFERENCE}/gateway`);
  await expect(page.getByRole("link", { name: /unbuffered/ })).toBeVisible();
});

test("asks nothing outside the portal", async ({ page, baseURL }) => {
  const outside: string[] = [];
  page.on("request", (r) => {
    const url = new URL(r.url());
    if (url.protocol.startsWith("http") && url.origin !== new URL(baseURL!).origin) outside.push(r.url());
  });
  await authenticate(page);
  await page.goto(REFERENCE);
  await expect(page.getByRole("heading", { name: "Get started" })).toBeVisible();
  expect(outside).toEqual([]);
});

test("an operation that is not there says so", async ({ page }) => {
  await authenticate(page);
  await page.addInitScript(() => localStorage.setItem("mock-persona", "admin"));
  await page.goto(`${REFERENCE}/get.no.such`);
  await expect(page.getByText("This version of the portal does not contain it.")).toBeVisible();
});
