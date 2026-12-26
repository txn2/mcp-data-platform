import type { Page } from "@playwright/test";

import { from, fromMenu, pressing } from "./helpers/opens";
import { openShareDialog, openShareDialogAccessMenu, openShareDialogPublicLink, openShareDialogSearching, openShareDialogWithRecipient } from "./route-actions";
import type { ScreenshotRoute } from "./route-types";

const at = (id: string, tab?: string) => `/portal/assets/${id}${tab ? `?tab=${tab}` : ""}`;
const MORE = "More for this asset";

/** One thing on the page of an asset. */
const shot = (slug: string, path: string, beforeCapture?: (page: Page) => Promise<void>): ScreenshotRoute => ({ slug, path, category: "user", beforeCapture });

const addUses = async (page: Page) => {
  await pressing("Add…")(page);
  await page.getByRole("dialog", { name: "Add assets or resources" }).waitFor();
};

/** The page of an asset (#3359 to #3364): each kind of content, each tab, and what opens over it. */
export const assetViewerRoutes: ScreenshotRoute[] = [
  shot("asset-html", at("ast-001")),
  shot("asset-deck", at("ast-deck")),
  shot("asset-svg", at("ast-002")),
  shot("asset-markdown", at("ast-003")),
  shot("asset-jsx", at("ast-004")),
  shot("asset-csv", at("ast-008")),
  shot("shared-asset", at("ast-ext-001")),
  shot("collection-asset", "/portal/collections/col-001/assets/ast-001"),

  shot("asset-producers", at("ast-001", "links"), from("Created by")),
  shot("asset-thumbnail", at("ast-003", "details"), from("Picture in lists")),
  shot("asset-provenance", at("ast-001", "data")),
  shot("asset-provenance-earlier", at("ast-001", "data"), pressing(/^Show \d+ earlier version/)),
  shot("asset-provenance-call", at("ast-003", "data"), async (page) => {
    await page.getByRole("list", { name: /^Queries and requests/ }).first().getByRole("button").first().click();
    await page.getByRole("dialog").waitFor();
  }),
  shot("asset-table", at("ast-008", "data"), from("As a table")),
  shot("asset-versions", at("ast-001", "versions")),
  shot("asset-old-version", "/portal/assets/ast-001?version=2"),
  shot("asset-refs", at("ast-001", "links")),
  shot("asset-referenced-by", at("ast-deck", "links")),
  shot("asset-used-by", at("ast-004", "links"), from("Used by")),
  shot("asset-ref-picker", at("ast-001", "links"), addUses),
  shot("asset-ref-picker-assets", at("ast-001", "links"), async (page) => {
    await addUses(page);
    await page.getByRole("dialog").getByRole("radiogroup").getByText("Assets", { exact: true }).click();
  }),

  shot("asset-metadata-edit", at("ast-001"), fromMenu(MORE, /^Edit name/)),
  shot("asset-metadata-edit-inherited", at("ast-002", "versions"), pressing(/^Change….*versions are kept/)),
  shot("asset-status", at("ast-001"), fromMenu(MORE, "Set status…")),
  shot("asset-verify", at("ast-001"), fromMenu(MORE, /^Verify/)),
  shot("asset-readers-see", at("ast-001"), fromMenu(MORE, /^Version readers see/)),
  shot("asset-copy", at("ast-001"), fromMenu(MORE, "Save a copy…")),
  shot("asset-to-trash", at("ast-001"), fromMenu(MORE, "Move to Trash…")),

  shot("asset-share", at("ast-001"), openShareDialog),
  shot("asset-share-search", at("ast-001"), openShareDialogSearching),
  shot("asset-share-access-menu", at("ast-001"), openShareDialogAccessMenu),
  shot("asset-share-public", at("ast-001"), openShareDialogPublicLink),
  shot("asset-share-recipient", at("ast-001"), openShareDialogWithRecipient),
];
