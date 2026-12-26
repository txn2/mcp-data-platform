import { type Page } from "@playwright/test";
import { type ScreenshotRoute } from "../route-manifest";

export async function waitForPageReady(
  page: Page,
  route: ScreenshotRoute,
): Promise<void> {
  // Bounded: pages that poll on an interval (e.g. the Indexing dashboard polls
  // every 5s) never reach a true network-idle, so this must time out and move
  // on rather than block until the per-test timeout.
  await page
    .waitForLoadState("networkidle", { timeout: 10_000 })
    .catch(() => {});

  if (route.waitFor) {
    await page
      .waitForSelector(route.waitFor, { timeout: 10_000 })
      .catch(() => {});
  }

  await loadingEnded(page);

  if (route.waitForThumbnails) {
    await waitForThumbnails(page, route.waitForThumbnails);
  }

  await page.waitForTimeout(800);

  if (route.beforeCapture) {
    await route.beforeCapture(page);
    // A step can load the page again, or a window can read what it shows.
    await loadingEnded(page);
  }
}

/** What stands in for content that is still loading. The skeleton's own class is under "motion-safe:", so it is found by its slot. */
const LOADING = ".animate-spin, .animate-pulse, [data-slot=skeleton]";

/**
 * loadingEnded waits until nothing stands in for content any more, but not
 * longer than 5 seconds: a running job shows its spinner for as long as it
 * runs, and such a page draws itself again on each poll, where Playwright's
 * own timeout is not honored. The timer decides then. The losing promise has
 * a catch, so that it is not an unhandled rejection.
 */
export async function loadingEnded(page: Page): Promise<void> {
  const ended = page
    .waitForFunction((sel) => document.querySelectorAll(sel).length === 0, LOADING, { timeout: 5_000 })
    .catch(() => {});
  await Promise.race([ended, page.waitForTimeout(5_000)]);
}

async function waitForThumbnails(
  page: Page,
  maxWaitMs: number,
): Promise<void> {
  const start = Date.now();
  let lastImgCount = 0;
  let stableCount = 0;

  while (Date.now() - start < maxWaitMs) {
    const imgCount = await page.evaluate(() => {
      const imgs = document.querySelectorAll("img[src*='blob:']");
      return imgs.length;
    });

    if (imgCount > lastImgCount) {
      lastImgCount = imgCount;
      stableCount = 0;
    } else {
      stableCount++;
    }

    if (stableCount >= 3 && imgCount > 0) break;

    await page.waitForTimeout(2000);
  }

  await page.waitForLoadState("networkidle");
  await page.waitForTimeout(1000);
}
