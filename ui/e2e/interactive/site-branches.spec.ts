import { test, expect, type Page } from "@playwright/test";
import { authenticate } from "../screenshots/helpers/auth";

// A site's branches (#2893) at the widths they are read at, against MSW: the
// list, a branch's checks and its dialogs fit the page with nothing scrolling
// sideways, and at phone width each row says which column a value is from.

async function openAt(page: Page, path: string, width: number): Promise<void> {
  await page.setViewportSize({ width: 1440, height: 900 });
  await authenticate(page);
  await page.setViewportSize({ width, height: 900 });
  await page.goto(`/portal${path}`);
}

async function sideScroll(page: Page): Promise<number> {
  return page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
}

for (const width of [1440, 900, 390]) {
  test(`at ${width}px the branches, the checks and the dialogs fit the page`, async ({ page }) => {
    await openAt(page, "/sites/marketing/branches", width);
    await expect(page.getByTestId("branch-marketing-2026")).toBeVisible();
    expect(await sideScroll(page), "the list scrolls the page").toBeLessThanOrEqual(1);
    await page.getByRole("button", { name: "New branch" }).click();
    const start = page.getByRole("dialog", { name: "New branch of marketing" });
    await expect(start.getByRole("button", { name: "Create branch" })).toBeInViewport();
    await start.getByRole("button", { name: "Cancel" }).click();

    await page.goto("/portal/sites/marketing-2026/release");
    const change = page.getByTestId("branch-change-about.html");
    await expect(change).toBeVisible();
    await expect(page.getByTestId("missing-/team/")).toBeVisible();
    expect(await sideScroll(page), "the checks scroll the page").toBeLessThanOrEqual(1);
    if (width === 390) await expect(change.getByText("In this branch:")).toBeVisible();
    await page.getByRole("button", { name: "Release into marketing" }).click();
    const release = page.getByRole("dialog", { name: "Release into marketing" });
    await expect(release.getByTestId("branch-release-steps")).toBeVisible();
    expect(await sideScroll(page), "the release dialog scrolls the page").toBeLessThanOrEqual(1);
  });
}
