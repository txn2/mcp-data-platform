import { test, expect, type Page } from "@playwright/test";
import { authenticate } from "../screenshots/helpers/auth";

// Admin > Platform feedback with the sentences agents write (#2923): 300
// characters in every field and an unbroken 120-character word. The old table
// printed each column's text over the columns beside it.

const LIST = "/portal/admin/platform-feedback";

async function open(page: Page, width = 1280, path = LIST): Promise<void> {
  // Signed in at the suite's width: a phone hides the nav that says so.
  await authenticate(page);
  await page.setViewportSize({ width, height: 900 });
  await page.goto(path);
}

/** Each piece of text in a post's row that is drawn past its own cell. */
async function spilled(page: Page): Promise<string[]> {
  return page.evaluate(() =>
    Array.from(document.querySelectorAll("[data-cell]")).flatMap((cell) => {
      const box = cell.getBoundingClientRect();
      const out: string[] = [];
      const walk = document.createTreeWalker(cell, NodeFilter.SHOW_TEXT);
      for (let n = walk.nextNode(); n; n = walk.nextNode()) {
        const range = document.createRange();
        range.selectNodeContents(n);
        for (const r of Array.from(range.getClientRects())) {
          if (r.width > 0 && (r.right > box.right + 1 || r.left < box.left - 1)) out.push(n.textContent ?? "");
        }
      }
      return out;
    }),
  );
}

/** What scrolls sideways. */
async function sideways(page: Page): Promise<string[]> {
  return page.evaluate(() =>
    [document.documentElement, document.body, ...Array.from(document.querySelectorAll("main"))]
      .filter((el) => el.scrollWidth > el.clientWidth + 1)
      .map((el) => `${el.tagName} ${el.scrollWidth}>${el.clientWidth}`),
  );
}

for (const width of [390, 768, 1280, 1920]) {
  test(`long posts stay in their cells at ${width}px`, async ({ page }) => {
    await open(page, width);
    await expect(page.getByTestId("post-pfb_long")).toBeVisible({ timeout: 20_000 });
    await expect(page.getByTestId("post-pfb_word")).toBeVisible();
    expect(await spilled(page)).toEqual([]);
    expect(await sideways(page)).toEqual([]);

    await page.getByRole("tab", { name: /^Improvements/ }).click();
    const row = page.getByTestId("post-pfb_cursor");
    await expect(row).toBeVisible();
    expect(await spilled(page)).toEqual([]);
    expect(await sideways(page)).toEqual([]);

    // What the reader needs is on screen at every width, the phone's included.
    await expect(row.getByText(/^Described/)).toBeVisible();
    await expect(row.getByText(/^A filter on trino_describe_table/)).toBeVisible();
    await expect(row.getByRole("button", { name: "Change status, Open" })).toBeVisible();
    await expect(row.locator(":visible", { hasText: /^4( reports)?$/ }).first()).toBeVisible();

    await page.goto(`${LIST}/pfb_long`);
    await expect(page.getByRole("heading", { name: "Blocked on manage_table" })).toBeVisible();
    await expect(page.getByText(/^Compare the totals in a quarterly/)).toHaveCount(1);
    expect(await sideways(page)).toEqual([]);
  });
}

test("the list opens on open posts, and marking one shipped takes it off", async ({ page }) => {
  await open(page);
  const tab = page.getByRole("tab", { name: /^Blocked/ });
  await expect(tab).toHaveText("Blocked 4", { timeout: 20_000 });
  await expect(page.locator('[data-testid^="post-"]')).toHaveCount(4);
  const before = await page.getByRole("button", { name: /^Shipped \d/ }).innerText();

  await page.getByTestId("post-pfb_csv").getByRole("button", { name: /Change status/ }).click();
  await page.getByRole("menuitem", { name: /Shipped/ }).click();
  await page.getByRole("textbox", { name: "Release" }).fill("v1.176.0");
  await page.getByRole("button", { name: "Save status" }).click();
  await expect(page.getByTestId("post-pfb_csv")).toHaveCount(0);
  await expect(tab).toHaveText("Blocked 3");
  await expect(page.getByRole("button", { name: `Shipped ${Number(before.split(" ")[1]) + 1}` })).toBeVisible();
  await expect(page).toHaveURL(new RegExp(`${LIST}$`));
});

test("a tool named only on page two is offered, and one page has no pager", async ({ page }) => {
  await open(page);
  await expect(page.getByTestId("post-pfb_long")).toBeVisible({ timeout: 20_000 });
  await expect(page.getByRole("button", { name: "Next page" })).toHaveCount(0);

  await page.getByRole("button", { name: /^Shipped \d/ }).click();
  await expect(page.getByRole("button", { name: "Next page" })).toBeVisible();
  await page.getByRole("combobox", { name: "Tool" }).click();
  await page.getByRole("option", { name: "notify" }).click();
  await expect(page.locator('[data-testid^="post-"]')).toHaveCount(1);
  await page.getByRole("combobox", { name: "Tool" }).click();
  await expect(page.getByRole("option")).toHaveText(["All tools", "fetch", "manage_asset", "manage_script", "manage_table", "notify", "s3_object"]);
});

test("clicking anywhere on a row opens its post, and a failed delivery leads to its posts", async ({ page }) => {
  await open(page);
  await page.getByRole("button", { name: "2 deliveries failed" }).click({ timeout: 20_000 });
  await expect(page.locator('[data-testid^="post-"]')).toHaveCount(2);
  const row = page.getByTestId("post-pfb_shared");
  const box = (await row.boundingBox())!;
  await page.mouse.click(box.x + box.width - 8, box.y + box.height - 8);
  await expect(page).toHaveURL(new RegExp(`${LIST}/pfb_shared$`));
});
