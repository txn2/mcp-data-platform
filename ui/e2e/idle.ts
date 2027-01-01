import type { Page, Request } from "@playwright/test";

const LIVE = "/api/v1/portal/live";
const QUIET_MS = 500;

/**
 * Follows the requests of a page and returns a wait for the moment when none was
 * running for half a second. Playwright's "networkidle" never comes on a page of
 * the portal: it keeps the stream of live updates open (#3601), which this leaves
 * out. Call it before the page is opened.
 */
export function followRequests(page: Page): (timeout?: number) => Promise<void> {
  const running = new Set<Request>();
  let last = Date.now();
  page.on("request", (r) => {
    if (new URL(r.url()).pathname !== LIVE) running.add(r);
    last = Date.now();
  });
  const over = (r: Request) => {
    if (running.delete(r)) last = Date.now();
  };
  page.on("requestfinished", over);
  page.on("requestfailed", over);
  return async (timeout = 30_000) => {
    const until = Date.now() + timeout;
    while (running.size > 0 || Date.now() - last < QUIET_MS) {
      if (Date.now() > until) throw new Error(`${running.size} requests were still running after ${timeout} ms`);
      await page.waitForTimeout(50);
    }
  };
}
