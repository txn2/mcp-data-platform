import { expect, test, type Page } from "@playwright/test";

import { authenticate } from "../screenshots/helpers/auth";

// How an asset stands (#2502, #2503) and links between assets (#2432), against
// the mock portal. A link in a page inside its frame is posted to the portal,
// which follows it only to an asset that the content really links to. The
// content is put through the mock API, and the page is reached without loading
// it again, so that the mock keeps what was put.

/** An asset that the signed-in person cannot open. */
const LOCKED = "ast-locked";
const MORE = "More for this asset";

async function putContent(page: Page, id: string, content: string) {
  const status = await page.evaluate(async ([url, body]) => (await fetch(url!, { method: "PUT", body })).status, [`/api/v1/portal/assets/${id}/content`, content] as const);
  expect(status).toBe(200);
}

async function goTo(page: Page, path: string) {
  await page.evaluate((p) => {
    history.pushState({}, "", p);
    window.dispatchEvent(new PopStateEvent("popstate"));
  }, path);
}

test("an outdated asset says so, and why, before anything else", async ({ page }) => {
  await authenticate(page);
  await page.goto("/portal/assets/ast-004");
  await expect(page.getByText("This asset is outdated.")).toBeVisible();
  await expect(page.getByText(/Replaced by the KPI scorecard dashboard/).first()).toBeVisible();
});

test("a status is set from the menu and can be undone", async ({ page }) => {
  await authenticate(page);
  await page.goto("/portal/assets/ast-003?tab=details");
  await page.getByRole("button", { name: MORE }).click();
  await page.getByRole("menuitem", { name: "Set status…" }).click();
  const sheet = page.getByRole("dialog", { name: "Set the status" });
  await sheet.getByRole("radio", { name: /^Draft/ }).click();
  await sheet.getByRole("button", { name: "Set status" }).click();
  await expect(sheet).toHaveCount(0);
  const parts = page.getByRole("tabpanel", { name: "Details" });
  await expect(parts.getByText("Draft", { exact: true }).first()).toBeVisible();
  await page.locator("[data-slot=toast]").getByRole("button", { name: "Undo" }).click();
  await expect(parts.getByText("No status").first()).toBeVisible();
});

test("an asset is verified, with what was checked", async ({ page }) => {
  await authenticate(page);
  await page.goto("/portal/assets/ast-002?tab=details");
  await page.getByRole("button", { name: MORE }).click();
  await page.getByRole("menuitem", { name: "Verify…" }).click();
  const sheet = page.getByRole("dialog", { name: "Verify this asset" });
  await sheet.getByRole("textbox", { name: "Checks you made" }).fill("Compared with the export of the pipeline.");
  await sheet.getByRole("button", { name: "Verify" }).click();
  await expect(sheet).toHaveCount(0);
  await expect(page.getByText("Compared with the export of the pipeline.").first()).toBeVisible();
});

test("an asset that changed after it was verified says which version was", async ({ page }) => {
  await authenticate(page);
  await page.goto("/portal/assets/ast-deck");
  await expect(page.getByText("This asset changed after it was verified.")).toBeVisible();
  await expect(page.getByText(/verified version 1\./)).toBeVisible();
});

test("a link in a document opens the other asset, and a closed one offers to ask for it", async ({ page }) => {
  await authenticate(page);
  await putContent(page, "ast-003", `# Guide\n\nSee [the regional review](mcp:asset:ast-deck).\n\nAnd [the locked one](mcp:asset:${LOCKED}).\n`);
  await goTo(page, "/portal/assets/ast-003");
  const link = page.getByRole("link", { name: "the regional review" });
  await expect(link).toHaveAttribute("href", "/portal/assets/ast-deck");
  // Nothing about the other one is told before the click.
  await expect(page.getByText("Q3 Regional Review")).toHaveCount(0);
  await link.click();
  await expect(page).toHaveURL(/\/portal\/assets\/ast-deck$/);
  await expect(page.getByRole("heading", { name: "Q3 Regional Review", level: 1 })).toBeVisible();

  await goTo(page, "/portal/assets/ast-003");
  await page.getByRole("link", { name: "the locked one" }).click();
  await expect(page).toHaveURL(new RegExp(`/portal/assets/${LOCKED}$`));
  await expect(page.getByRole("button", { name: "Ask for access" })).toBeVisible();
});

test("a page in its frame opens what it links to, and nothing it does not", async ({ page }) => {
  await authenticate(page);
  await putContent(page, "ast-001", `<!DOCTYPE html><html><head><title>Links</title></head><body>
<p><a id="regional" href="mcp:asset:ast-deck">Regional detail</a></p>
<p><a id="locked" href="mcp:asset:${LOCKED}">Locked detail</a></p>
<script>parent.postMessage({ type: "mcp-asset-link", id: "ast-002" }, "*");</script>
</body></html>`);
  await goTo(page, "/portal/assets/ast-001");
  const frame = page.frameLocator('iframe[title="HTML Preview"]');
  await expect(frame.locator("#regional")).toBeVisible();
  // The script names an asset that the page does not link to.
  await expect(page).toHaveURL(/\/portal\/assets\/ast-001$/);
  await frame.locator("#regional").click();
  await expect(page).toHaveURL(/\/portal\/assets\/ast-deck$/);

  await goTo(page, "/portal/assets/ast-001");
  await frame.locator("#locked").click();
  await expect(page).toHaveURL(new RegExp(`/portal/assets/${LOCKED}$`));
});

test("what links to an asset is listed with it", async ({ page }) => {
  await authenticate(page);
  await putContent(page, "ast-003", "See [the regional review](mcp:asset:ast-deck).");
  await goTo(page, "/portal/assets/ast-deck?tab=links");
  await expect(page.getByRole("tabpanel", { name: "Links" }).getByRole("link", { name: "Weekly Inventory Report" }).first()).toBeVisible();
});
