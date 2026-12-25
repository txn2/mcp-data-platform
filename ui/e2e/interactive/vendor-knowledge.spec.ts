import { test, expect } from "@playwright/test";
import { authenticate } from "../screenshots/helpers/auth";

// #2880 criterion 18: a vendor page is shown without running anything its
// vendor wrote. The seeded vendor page (MSW) carries a script element, an
// image whose onerror sets a flag, a Markdown image and a Mermaid diagram,
// all addressed to the vendor's host. None may run, and the browser may not
// send a single request to that host.

const vendorHost = "docs.stripe.example";

test("a vendor page runs none of its markup and loads nothing from the vendor", async ({ page }) => {
  const toVendor: string[] = [];
  page.on("request", (req) => {
    if (new URL(req.url()).hostname === vendorHost) toVendor.push(req.url());
  });

  await authenticate(page);
  await page.goto("/portal/knowledge/pages/kp-vendor-stripe-overview");
  await expect(page.getByRole("heading", { name: "When to use the Stripe API", level: 1 })).toBeVisible();
  await expect(page.getByRole("main").getByText(/It changes when Stripe brings out a new version/)).toBeVisible();
  await expect(page.getByRole("button", { name: "Edit", exact: true })).toHaveCount(0);

  // The Markdown image is named, not fetched; the diagram is not drawn.
  await expect(page.getByText("A picture on another site is not shown here:")).toBeVisible();
  await expect(page.getByText(`${vendorHost}/flow.png`, { exact: true })).toBeVisible();
  await expect(page.getByText("A diagram on this page is not drawn here.")).toBeVisible();

  // The raw markup is never an element.
  const body = page.locator("[data-feedback-anchorable]");
  await expect(body.locator("script")).toHaveCount(0);
  await expect(body.locator("img")).toHaveCount(0);

  // Give an onerror or a late fetch time to happen, then check none did.
  await page.waitForLoadState("networkidle");
  expect(await page.evaluate(() => (window as unknown as { __vendorRan?: string }).__vendorRan)).toBeUndefined();
  expect(toVendor).toEqual([]);
});
