import { type Page } from "@playwright/test";
import { openAssetProvenance, openResourceDetail } from "./route-actions";
import { openResourceNamed } from "./route-actions-library";

// The capture actions for the reference surface (#1475, #1488), both ends of
// it: the panel on the asset that lists what it depends on -- uploaded files
// and other assets alike -- and the section on the target that lists what
// depends on it.
//
// They are a module of their own because route-actions.ts is at its line
// ceiling, and a file that has to be split is better split along a surface
// than at whatever line the limit falls on.

/**
 * openAssetReferencedBy opens the list of knowledge pages that cite the asset,
 * from the button beside the version picker (#1792).
 */
export async function openAssetReferencedBy(page: Page): Promise<void> {
  await page.getByRole("button", { name: /referenced by/i }).click();
  await page.getByRole("dialog").waitFor({ state: "visible", timeout: 10_000 });
  await page.waitForTimeout(300);
}

/**
 * openAssetRefs opens the asset viewer's metadata sidebar and scrolls to what
 * the asset's content references (#1475, #1488). The sidebar is closed until
 * "Show details" is pressed, so the panel is not merely below the fold -- it is
 * not mounted.
 */
export async function openAssetRefs(page: Page): Promise<void> {
  await openAssetProvenance(page);
  await page
    .getByTestId("asset-refs")
    .scrollIntoViewIfNeeded({ timeout: 10_000 })
    .catch(() => {});
  await page.waitForTimeout(500);
}

/**
 * openAssetRefPicker opens the same panel's picker, which is the one state
 * naming what a reference gives away and who this asset is currently shared
 * with -- the sentence the reader is meant to read before confirming.
 */
export async function openAssetRefPicker(page: Page): Promise<void> {
  await openAssetRefs(page);
  // Scoped to the panel: the asset's toolbar has its own Add to collection.
  await page.getByTestId("asset-refs").getByRole("button", { name: "Add", exact: true }).click({ timeout: 10_000 });
  await page.getByTestId("asset-ref-picker").waitFor({ timeout: 10_000 });
  await page.waitForTimeout(500);
}

/**
 * openAssetRefPickerAssets opens the picker on its second tab, the assets this
 * reader can open (#1488). It is a capture of its own because the tab is what
 * makes the second kind of reference reachable at all: a reader who never
 * pressed it would take the picker for a file picker.
 */
export async function openAssetRefPickerAssets(page: Page): Promise<void> {
  await openAssetRefPicker(page);
  await page.getByRole("tab", { name: "Assets" }).click({ timeout: 10_000 });
  await page.waitForTimeout(700);
}

/**
 * openAssetUsedBy scrolls the asset viewer's sidebar to the section naming the
 * assets that read this one's content (#1488) -- the reverse of the panel
 * above, and what tells an owner before an edit or a delete that something else
 * is serving from it.
 */
export async function openAssetUsedBy(page: Page): Promise<void> {
  await openAssetProvenance(page);
  await page
    .getByTestId("used-by-assets")
    .scrollIntoViewIfNeeded({ timeout: 10_000 })
    .catch(() => {});
  await page.waitForTimeout(500);
}

/**
 * openAssetThumbnail scrolls the sidebar to the panel showing the tile everyone
 * else sees of this asset, and the control that asks for it to be taken again
 * (#1497). It is a capture of its own because the tile and the way back from a
 * wrong one are what the panel exists to put in front of an owner.
 */
export async function openAssetThumbnail(page: Page): Promise<void> {
  await openAssetProvenance(page);
  await page
    .getByTestId("thumbnail-panel")
    .scrollIntoViewIfNeeded({ timeout: 10_000 })
    .catch(() => {});
  await page.waitForTimeout(500);
}

/**
 * openResourceUsedByAssets opens a managed image an asset's content references
 * and scrolls to the section naming what is holding it up (#1475).
 *
 * It is a persona-scoped file rather than the global one the other resource
 * captures use, because the references in the fixture are to the images a
 * report actually embeds, and the flag this section exists for -- an asset with
 * a public link makes the file readable by anyone holding it -- only appears
 * where something references it.
 */
export async function openResourceUsedByAssets(page: Page): Promise<void> {
  await openResourceNamed(page, "Warehouse Floor Plan", "data-engineer");
  await page
    .getByTestId("used-by-assets")
    .scrollIntoViewIfNeeded({ timeout: 10_000 })
    .catch(() => {});
  await page.waitForTimeout(500);
}

/**
 * openResourceThumbnail scrolls a managed resource's sidebar to the tile
 * everyone else sees of the file, and the control that asks for it to be taken
 * again (#1568).
 *
 * It sits beside openAssetThumbnail rather than with the other resource actions
 * for the reason this module exists at all: route-actions.ts is at its line
 * ceiling, and one panel captured on both kinds is a better seam than the line
 * the limit happens to fall on.
 */
export async function openResourceThumbnail(page: Page): Promise<void> {
  await openResourceDetail(page);
  await page
    .getByTestId("thumbnail-panel")
    .scrollIntoViewIfNeeded({ timeout: 10_000 })
    .catch(() => {});
  await page.waitForTimeout(500);
}

/**
 * openAssetProducers scrolls the asset viewer's sidebar to the section naming
 * what wrote this file (#1569): the script that refreshes it and the person who
 * has edited it, with the one that created it marked.
 *
 * It is a capture of its own rather than part of the provenance one because the
 * two answer different questions and sit next to each other saying so:
 * provenance is which data calls the content was built from, this is who did
 * the building.
 */
export async function openAssetProducers(page: Page): Promise<void> {
  await openAssetProvenance(page);
  await page
    .getByTestId("producers-panel")
    .scrollIntoViewIfNeeded({ timeout: 10_000 })
    .catch(() => {});
  await page.waitForTimeout(500);
}

/**
 * openResourceProducers opens a managed file a script rewrites and scrolls to
 * what wrote it (#1569). A resource recorded only an uploader before this, and
 * for a run that was the script's name -- so this is the section that shows a
 * file with two writers at all.
 */
export async function openResourceProducers(page: Page): Promise<void> {
  await openResourceNamed(page, "Warehouse Floor Plan", "data-engineer");
  await page
    .getByTestId("producers-panel")
    .scrollIntoViewIfNeeded({ timeout: 10_000 })
    .catch(() => {});
  await page.waitForTimeout(500);
}

/**
 * openScriptProduced scrolls a script's page to everything it has written
 * across every run (#1569), including a file it wrote that has since been
 * deleted. The run history above it answers what one run did; this is the
 * aggregate those accounts add up to, and it is the answer to "what goes stale
 * if I retire this script".
 */
export async function openScriptProduced(page: Page): Promise<void> {
  await page
    .getByTestId("script-produced")
    .scrollIntoViewIfNeeded({ timeout: 10_000 })
    .catch(() => {});
  await page.waitForTimeout(500);
}
