import type { Page } from "@playwright/test";

import { unfold } from "./helpers/opens";
import { type ScreenshotRoute } from "./route-types";

const press = (page: Page, name: string | RegExp) => page.getByRole("button", { name }).first().click();

async function menu(page: Page, item: string) {
  await press(page, "More for this table");
  await page.getByRole("menuitem", { name: item }).click();
}

const PAGE = "/portal/scratch-tables";

/** Scratch tables: the list, one table in each of its states, and the comparison for administrators. */
export const scratchTableRoutes: ScreenshotRoute[] = [
  { slug: "scratch-tables", path: PAGE, category: "user" },
  { slug: "scratch-tables-attention", path: `${PAGE}?f.state=older&f.state=stuck&f.state=failed&f.state=file_gone`, category: "user" },
  { slug: "scratch-tables-make", path: PAGE, category: "user", beforeCapture: (page) => press(page, "Make a table") },
  { slug: "scratch-table-detail", path: `${PAGE}/reg_2f1c8a`, category: "user" },
  { slug: "scratch-table-stale", path: `${PAGE}/reg_7b3d90`, category: "user" },
  { slug: "scratch-table-long-name", path: `${PAGE}/reg_c71b45`, category: "user" },
  { slug: "scratch-table-follow-failed", path: `${PAGE}/reg_e19c42`, category: "user" },
  { slug: "scratch-table-making", path: `${PAGE}/reg_copy02`, category: "user" },
  { slug: "scratch-table-file-gone", path: `${PAGE}/reg_a04e12`, category: "user" },
  { slug: "scratch-table-columns", path: `${PAGE}/reg_2f1c8a`, category: "user", beforeCapture: (page) => menu(page, "Change the columns…") },
  { slug: "scratch-table-follow", path: `${PAGE}/reg_7b3d90`, category: "user", beforeCapture: async (page) => { await unfold(page); await press(page, "Change what happens when the file changes"); } },
  { slug: "scratch-table-remove", path: `${PAGE}/reg_2f1c8a`, category: "user", beforeCapture: (page) => menu(page, "Remove the table…") },
  { slug: "scratch-tables-reconcile", path: `${PAGE}/reconcile`, category: "admin" },
  {
    slug: "scratch-tables-reconcile-remove",
    path: `${PAGE}/reconcile`,
    category: "admin",
    beforeCapture: async (page) => {
      await page.getByRole("checkbox", { name: /Select all 4/ }).check();
      await press(page, /^Remove 4/);
    },
  },
];
