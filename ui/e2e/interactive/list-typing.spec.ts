import { expect, test } from "@playwright/test";

import { authenticate } from "../screenshots/helpers/auth";

// #3734: with 200 sites, what is typed in the search box is found within 100 ms
// of the last key. The server of this page takes 400 ms for an answer.
test("the Sites list answers a key within 100 ms", async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("mock-sites", "many"));
  await authenticate(page);
  await page.goto("/portal/sites");
  await expect(page.getByText("200 sites", { exact: false }).first()).toBeVisible();
  // Every row is read once the first page is there.
  await page.waitForResponse((r) => r.url().includes("/sites/list") && r.url().includes("per_page=200"));
  const box = page.getByRole("searchbox", { name: "Search sites" });
  await box.pressSequentially("store-19");
  const took = await page.evaluate(() => new Promise<number>((done) => {
    const input = document.querySelector<HTMLInputElement>('input[aria-label="Search sites"]')!;
    const names = () => [...document.querySelectorAll("main tbody a")].map((a) => a.textContent);
    const write = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!;
    const from = performance.now();
    write.call(input, "store-199");
    input.dispatchEvent(new Event("input", { bubbles: true }));
    const look = () => {
      const shown = names();
      if (shown.includes("store-199") && !shown.includes("store-198")) done(performance.now() - from);
      else requestAnimationFrame(look);
    };
    look();
  }));
  expect(took).toBeLessThan(100);
});
