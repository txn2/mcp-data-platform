import type { Page } from "@playwright/test";

import { fromMenu, pressing } from "./helpers/opens";
import type { ScreenshotRoute } from "./route-types";

const user = (slug: string, path: string, beforeCapture?: (page: Page) => Promise<void>): ScreenshotRoute => ({ slug, path, category: "user", beforeCapture });
const admin = (slug: string, path: string, beforeCapture?: (page: Page) => Promise<void>): ScreenshotRoute => ({ slug, path, category: "admin", beforeCapture });

/** Marks the first few rows of a list, so that the bar of what can be done with them stands under it. */
export const choosing = (n: number) => async (page: Page) => {
  const boxes = page.getByRole("checkbox", { name: /^Select (?!all|these)/ });
  if (!(await boxes.first().isVisible())) await page.getByRole("button", { name: "Select", exact: true }).click();
  for (let i = 0; i < n; i++) await boxes.nth(i).click();
  await page.getByRole("region", { name: /^Selected in/ }).waitFor();
};

/** Assets with what tidies them, views and collections (#3354 to #3358, #3363, #3365). */
export const libraryRoutes: ScreenshotRoute[] = [
  user("my-assets", "/portal/assets"),
  user("assets-pictures", "/portal/assets?layout=pictures"),
  user("assets-shared", "/portal/assets?f.scope=shared"),
  user("assets-bulk-selected", "/portal/assets", choosing(2)),
  user("assets-preview", "/portal/assets", fromMenu("Actions for Weekly Inventory Report", "Preview")),
  user("assets-unused", "/portal/unused"),
  user("assets-duplicates", "/portal/duplicates"),
  user("assets-trash", "/portal/trash"),
  user("assets-trash-empty", "/portal/trash", async (page) => {
    await pressing("Empty Trash…")(page);
    await page.getByRole("dialog").waitFor();
  }),
  user("assets-views", "/portal/views"),
  user("assets-view-board", "/portal/views/view-001"),
  user("collections", "/portal/collections"),
  user("collection-new", "/portal/collections", async (page) => {
    await pressing("New collection")(page);
    await page.getByRole("dialog", { name: "New collection" }).waitFor();
  }),
  user("collection-view", "/portal/collections/col-001"),
  user("collection-edit", "/portal/collections/col-001/edit"),
];

/** What everybody has, for administrators (#3449, #3450, #3452). */
export const adminLibraryRoutes: ScreenshotRoute[] = [
  admin("admin-assets", "/portal/admin/assets"),
  admin("admin-assets-owner", "/portal/admin/assets", async (page) => {
    await choosing(2)(page);
    const bar = page.getByRole("region", { name: /^Selected in/ });
    const direct = bar.getByRole("button", { name: "Change the owner…" });
    if (await direct.isVisible()) await direct.click();
    else {
      await bar.getByRole("button", { name: /^(More|Actions)$/ }).click();
      await page.getByRole("menuitem", { name: "Change the owner…" }).click();
    }
    await page.getByRole("dialog", { name: "Change the owner" }).waitFor();
  }),
  admin("admin-asset-detail", "/portal/admin/assets/ast-007"),
  admin("admin-collections", "/portal/admin/collections"),
  admin("admin-collection-detail", "/portal/admin/collections/col-agent-001"),
  admin("admin-collection-edit", "/portal/admin/collections/col-agent-001/edit"),
  admin("admin-tags", "/portal/admin/tags"),
];
