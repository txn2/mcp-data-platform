import type { Page } from "@playwright/test";

import { from, fromMenu, pressing } from "./helpers/opens";
import { openShareDialog } from "./route-actions";
import { choosing } from "./route-library";
import type { ScreenshotRoute } from "./route-types";

const MINE = "/portal/resources";
const ALL = "/portal/admin/resources";
const MORE = "More for this file";

const user = (slug: string, path: string, beforeCapture?: (page: Page) => Promise<void>): ScreenshotRoute => ({ slug, path: `${MINE}${path}`, category: "user", beforeCapture });
const admin = (slug: string, path: string, beforeCapture?: (page: Page) => Promise<void>): ScreenshotRoute => ({ slug, path: `${ALL}${path}`, category: "admin", beforeCapture });

const makeTable = async (page: Page) => {
  await pressing("Make a table")(page);
  const sheet = page.getByRole("dialog", { name: "Make a table from this file" });
  await sheet.waitFor();
  return sheet;
};

/** A list whose cells have line breaks cannot be a table as it is, and a corrected version is offered. */
const refused = async (page: Page) => {
  const sheet = await makeTable(page);
  const place = sheet.getByRole("combobox", { name: /^Connection/ });
  if (await place.isVisible()) {
    await place.click();
    await page.getByRole("option").first().click();
  }
  await sheet.getByRole("button", { name: "Make the table" }).click();
  const repair = sheet.getByRole("button", { name: "Save a corrected version and make the table" });
  await repair.waitFor();
  return repair;
};

const repaired = async (page: Page) => {
  await (await refused(page)).click();
  await page.getByRole("dialog").waitFor({ state: "hidden" });
};

/** The files of the reader (#3349 to #3353). */
export const userResourceRoutes: ScreenshotRoute[] = [
  user("resources", ""),
  user("resources-persona", "/lib/data-engineer"),
  user("resources-libraries", "/lib/all"),
  user("resources-pictures", "/lib/data-engineer/visual?layout=pictures"),
  user("resources-shared-with-me", "/lib/shared-with-me"),
  user("resources-external-files", "/lib/outside"),
  user("resources-global", "/lib/global"),
  user("resource-upload", "/lib/global/documentation", async (page) => {
    await pressing("Upload")(page);
    await page.getByRole("dialog", { name: "Upload to “documentation”" }).waitFor();
  }),
  user("resources-preview", "/lib/global/documentation", fromMenu("Actions for SQL Style Guide", "Details")),
  user("resources-multi-select", "/lib/data-engineer/visual", choosing(3)),
  user("resources-context-menu", "/lib/global/documentation", async (page) => {
    await pressing("Actions for SQL Style Guide")(page);
    await page.getByRole("menu").waitFor();
  }),
  user("resources-empty-folder", "/lib/global/templates/drafts"),
];

/** The files of everybody, and the page of one. */
export const adminResourceRoutes: ScreenshotRoute[] = [
  admin("admin-resources", "/lib/data-engineer"),
  admin("resource-tree", ""),
  admin("resource-folder", "/lib/inventory-analyst/reference/dictionaries"),
  admin("resource-search", "/lib/global/documentation?q=data"),
  admin("resource-multi-select-move", "/lib/data-engineer/runbooks", async (page) => {
    await choosing(2)(page);
    const bar = page.getByRole("region", { name: /^Selected in/ });
    const direct = bar.getByRole("button", { name: "Move…" });
    if (await direct.isVisible()) await direct.click();
    else {
      await bar.getByRole("button", { name: "Actions" }).click();
      await page.getByRole("menuitem", { name: "Move…" }).click();
    }
    await page.getByRole("dialog", { name: /^Move/ }).waitFor();
  }),
  admin("resource-detail", "/res-001"),
  admin("resource-lifecycle", "/res-001?tab=versions"),
  admin("resource-share", "/res-001", openShareDialog),
  admin("resource-thumbnail", "/res-001?tab=details", from("Picture in lists")),
  admin("resource-move", "/res-009", fromMenu(MORE, "Move to…")),
  admin("resource-used-by-assets", "/res-001?tab=used"),
  admin("resource-producers", "/res-029?tab=details", from("Created by")),
  admin("resource-table", "/res-015?tab=details", from("As a table")),
  admin("resource-table-register", "/res-015?tab=details", async (page) => { await makeTable(page); }),
  admin("resource-table-repair-offer", "/res-011?tab=details", async (page) => { await refused(page); }),
  admin("resource-table-repaired", "/res-011?tab=details", async (page) => {
    await repaired(page);
    await from("As a table")(page);
  }),
  admin("resource-corrected-version", "/res-011?tab=details", async (page) => {
    await repaired(page);
    await page.getByRole("tab", { name: /^Versions/ }).click();
  }),
];
