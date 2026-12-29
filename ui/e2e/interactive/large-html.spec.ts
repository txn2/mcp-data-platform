import { expect, test, type Page } from "@playwright/test";
import { authenticate } from "../screenshots/helpers/auth";

// HTML past 2 MB (#3704): the browser draws it in its own frame, whatever its
// size, up to 32 MB. The documents are made in the page, so no fixture of 31 MB
// is stored or sent, and the record and the content are answered here because
// the mock server's records are all small.

const ID = "ast-001";
const MB = 1024 * 1024;

/** Answers the asset's record with this size, and its content with a page of exactly it. */
async function storeHTML(page: Page, bytes: number): Promise<void> {
  await page.addInitScript(
    ([id, size]) => {
      const start = `<!doctype html><html><head><title>Stores</title></head><body><p id="drawn">Waiting</p><iframe src="https://player.vimeo.com/video/76979871"></iframe><script>const data=\``;
      const end = `\`;document.getElementById("drawn").textContent="Read "+data.length+" characters";</script></body></html>`;
      const row = "1,https://example.com/store/1,forms/,12.5;";
      const real = window.fetch;
      window.fetch = async (input, init) => {
        const path = new URL(input instanceof Request ? input.url : String(input), location.origin).pathname;
        if (path === `/api/v1/portal/assets/${id}/content`) {
          const room = (size as number) - start.length - end.length;
          return new Response(start + row.repeat(Math.ceil(room / row.length)).slice(0, room) + end, { headers: { "Content-Type": "text/html" } });
        }
        const answer = await real(input, init);
        if (path !== `/api/v1/portal/assets/${id}` || !answer.ok) return answer;
        return Response.json({ ...(await answer.json()), size_bytes: size });
      };
      const slow: number[] = [];
      (window as unknown as { slow: number[] }).slow = slow;
      new PerformanceObserver((l) => slow.push(...l.getEntries().map((e) => Math.round(e.duration)))).observe({ type: "longtask" });
    },
    [ID, bytes] as const,
  );
}

const drawn = (page: Page) => page.frameLocator('iframe[title="HTML Preview"]').locator("#drawn");

for (const mb of [3, 10, 31]) {
  test(`a page of ${mb} MB is drawn and its script runs`, async ({ page }) => {
    await authenticate(page);
    await storeHTML(page, mb * MB);
    const from = Date.now();
    await page.goto(`/portal/assets/${ID}`);
    await expect(drawn(page)).toHaveText(/^Read \d+ characters$/, { timeout: 30_000 });
    const took = Date.now() - from;
    const slowest = await page.evaluate(() => Math.max(0, ...(window as unknown as { slow: number[] }).slow));
    const said = `${mb} MB: drawn after ${took} ms, longest time the page did not answer ${slowest} ms`;
    console.log(said);
    test.info().annotations.push({ type: "time", description: said });
    // The video beside it is a card, so the steps before the frame ran on the whole of it.
    await expect(page.frameLocator('iframe[title="HTML Preview"]').getByRole("button", { name: "Watch on Vimeo" })).toBeVisible();
    await expect(page.getByRole("button", { name: "Edit HTML" })).toHaveAccessibleDescription(`This file is ${mb} MB. Files up to 2 MB can be edited here.`);
  });
}

test("a page of 33 MB is a download, and says what the limit is", async ({ page }) => {
  await authenticate(page);
  await storeHTML(page, 33 * MB);
  await page.goto(`/portal/assets/${ID}`);
  await expect(page.getByText("This file is 33 MB. Up to 32 MB can be shown in the preview.")).toBeVisible();
  await expect(page.locator('iframe[title="HTML Preview"]')).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Download", exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Edit HTML" })).toHaveAccessibleDescription("This file is 33 MB. Files up to 2 MB can be edited here.");
});

test("the reason an edit is not available is shown when the button is pressed", async ({ page }) => {
  await authenticate(page);
  await storeHTML(page, 3 * MB);
  await page.goto(`/portal/assets/${ID}`);
  // It is off but answers a press, which Playwright takes for a button that is not ready.
  await page.getByRole("button", { name: "Edit HTML" }).click({ force: true });
  await expect(page.getByRole("tooltip")).toContainText("Files up to 2 MB can be edited here.");
  await expect(drawn(page)).toHaveText(/^Read/);
});
