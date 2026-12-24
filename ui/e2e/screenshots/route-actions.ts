import { expect, type Locator, type Page } from "@playwright/test";
import { openResourceNamed, openTopLevelFolder } from "./route-actions-library";
import { appears } from "./helpers/appears";

/**
 * Capture actions that more than one route in the manifest performs, or that
 * are long enough to crowd it out. A route with a one-off `beforeCapture`
 * keeps it inline; these live here so the manifest stays a readable list of
 * routes rather than a file of closures.
 */

/** openShareDialog opens the asset viewer's Share dialog on its Share view (#2291). */
export async function openShareDialog(page: Page): Promise<void> {
  await page.getByRole("button", { name: "Share", exact: true }).first().click();
  await page.getByRole("dialog").getByText("People with access").waitFor();
  await page.waitForTimeout(500);
}

/**
 * openShareDialogAccessMenu opens General access's menu, the one place the
 * three modes are described side by side (#2291).
 */
export async function openShareDialogAccessMenu(page: Page): Promise<void> {
  await openShareDialog(page);
  await page.getByRole("button", { name: /^General access:/ }).click();
  await page.getByRole("menuitemradio", { name: /Only people added/ }).waitFor();
  await page.waitForTimeout(300);
}

/**
 * openAssetProvenance opens the asset viewer's metadata sidebar, which is where
 * the provenance panel lives: the calls the asset was built from, grouped by
 * the write that captured them (#1320).
 */
export async function openAssetProvenance(page: Page): Promise<void> {
  await page.getByRole("button", { name: "Show details" }).click();
  await page.getByText("Provenance").first().waitFor();
  await page.waitForTimeout(400);
}

/**
 * openAssetMetadataEdit opens the asset viewer's metadata sidebar and puts it in
 * edit mode, which is the only state showing the retention control: how much
 * version history this asset keeps (#1421).
 */
export async function openAssetMetadataEdit(page: Page): Promise<void> {
  await openAssetProvenance(page);
  await page.getByRole("button", { name: "Edit" }).first().click();
  await page.getByText("Version history").waitFor();
  await page.waitForTimeout(400);
}

/**
 * openAssetProvenanceEarlier opens the disclosure every capture but the newest
 * sits behind, and then one of those captures. It is the only state showing an
 * earlier write's calls, which the panel no longer renders all at once (#1422).
 */
export async function openAssetProvenanceEarlier(page: Page): Promise<void> {
  await openAssetProvenance(page);
  await page.getByRole("button", { name: /earlier capture/ }).click();
  await page.getByRole("button", { name: /Version \d/ }).first().click();
  await page.waitForTimeout(400);
}

/**
 * openAssetProvenanceCall opens one captured call from the provenance panel,
 * which is the only state showing the statement, the stated purpose, the
 * outcome, and the mcp:call: reference an agent cites (#1320). The call it
 * opens belongs to an earlier capture, so it walks through the disclosure.
 */
export async function openAssetProvenanceCall(page: Page): Promise<void> {
  await openAssetProvenanceEarlier(page);
  await page.getByRole("button", { name: /Trino Query/ }).first().click();
  await page.getByRole("dialog").waitFor();
  await page.waitForTimeout(400);
}

/**
 * openAssetVersionPicker opens the asset viewer's version list, the only state
 * showing when each version was written. A scheduled script refreshes an asset
 * hourly, so the version number alone does not identify one (#1422).
 */
export async function openAssetVersionPicker(page: Page): Promise<void> {
  await page.getByRole("combobox", { name: "Asset version" }).click();
  await page.getByRole("listbox").waitFor();
  await page.waitForTimeout(400);
}

/**
 * openShareDialogPublicLink shows the Share view of an asset whose general
 * link anyone can open: what is asked first, what the link does, and the date
 * it stops working (#2291).
 */
export async function openShareDialogPublicLink(page: Page): Promise<void> {
  await openShareDialog(page);
  await page.getByRole("button", { name: /^General access:/ }).click();
  await page.getByRole("menuitemradio", { name: /Anyone with the link/ }).click();
  await page.getByRole("dialog", { name: "Let anyone with the link open this?" }).getByRole("button", { name: "Turn on" }).click();
  await page.getByText("No sign-in. Anyone the link is forwarded to can open it.").waitFor();
  await page.waitForTimeout(300);
}

/**
 * openShareDialogWithRecipient searches for a person and a guest and adds
 * both, the Adding people state: who was chosen, what a guest can do, Tell them
 * and the message (#2291).
 */
export async function openShareDialogWithRecipient(page: Page): Promise<void> {
  await openShareDialog(page);
  const dialog = page.getByRole("dialog");
  await dialog.getByRole("combobox", { name: "People, personas or an email address" }).fill("emily");
  await page.getByRole("option", { name: /Emily Watson/ }).click();
  await dialog.getByRole("combobox", { name: "People, personas or an email address" }).fill("lee@partner.example");
  await page.getByRole("option", { name: /lee@partner\.example/ }).click();
  await dialog.getByLabel("Message").fill("The Q3 numbers you asked about.");
  await page.waitForTimeout(300);
}

/**
 * openShareDialogSearching types two letters into the Share view's box, the
 * state that lists the matching personas and people (#2291).
 */
export async function openShareDialogSearching(page: Page): Promise<void> {
  await openShareDialog(page);
  await page.getByRole("dialog").getByRole("combobox", { name: "People, personas or an email address" }).fill("da");
  await page.getByRole("listbox").waitFor();
  await page.waitForTimeout(400);
}

/**
 * openFeedbackMentionComposer opens an asset's feedback panel and starts a new
 * thread whose body carries an @-mention, which is the only state showing the
 * audience-scoped type-ahead (#627).
 */
export async function openFeedbackMentionComposer(page: Page): Promise<void> {
  const btn = page.getByRole("main").getByRole("button", { name: /Feedback/ }).first();
  if (!(await appears(btn))) return;
  await btn.click();
  const newBtn = page.getByRole("button", { name: "Add", exact: true });
  if (!(await appears(newBtn))) return;
  await newBtn.click();
  await page.getByPlaceholder("Write your feedback").fill("cc @marcus");
  await page.waitForTimeout(500);
}

/**
 * openKnowledgeGraph switches the knowledge-pages surface to its graph layout
 * and brings the canvas into the viewport: it sits below the hub header, so a
 * capture of the top of the page would show only its first third.
 */
export async function openKnowledgeGraph(page: Page): Promise<void> {
  await page
    .getByRole("button", { name: "Graph" })
    .click({ timeout: 10_000 })
    .catch(() => {});
  await page.waitForTimeout(600);
  await page
    .getByRole("application", { name: "Knowledge graph" })
    .scrollIntoViewIfNeeded({ timeout: 10_000 })
    .catch(() => {});
  await page.waitForTimeout(400);
}

/**
 * openInsightReviewDrawer switches the insights tab from its "My Insights"
 * default (cards, no table) to the reviewer "Review queue" sub-tab and opens the
 * first row's InsightDrawer. Each click may no-op when a drawer is already open
 * from the prior theme (light and dark share one page and a same-hash navigation
 * does not reload); the open drawer is what the capture wants, so failures are
 * swallowed.
 */
export async function openInsightReviewDrawer(page: Page): Promise<void> {
  await page
    .getByRole("tab", { name: /Review queue/i })
    .click({ timeout: 10_000 })
    .catch(() => {});
  await page.waitForTimeout(400);
  const row = page.locator("table tbody tr").first();
  await row.click({ timeout: 10_000 }).catch(() => {});
  await page.waitForTimeout(600);
}

/**
 * openInsightReviewClaim opens the review queue on the insight whose claim text
 * matches, rather than on whichever row happens to be newest. The observed
 * warehouse state (#1219) is attached to specific fixtures, so a capture of it
 * has to name the row it wants.
 */
async function openInsightReviewClaim(page: Page, claim: RegExp): Promise<void> {
  // A drawer left open by the previous capture (light and dark share one page,
  // and a hash-only navigation does not reload) covers the rows, so its overlay
  // would swallow the click that picks this capture's row.
  await page.keyboard.press("Escape");
  await page.waitForTimeout(300);
  await page
    .getByRole("tab", { name: /Review queue/i })
    .click({ timeout: 10_000 })
    .catch(() => {});
  await page.waitForTimeout(400);
  await page
    .locator("table tbody tr")
    .filter({ hasText: claim })
    .first()
    .click({ timeout: 10_000 });
  await page.waitForTimeout(600);
}

/**
 * openInsightObservedState opens a pending claim whose entity the query provider
 * resolved: the drawer states what the entity is queryable as and how many rows
 * it currently holds, beside the claim being decided.
 */
export async function openInsightObservedState(page: Page): Promise<void> {
  await openInsightReviewClaim(page, /daily_sales lags the source system/);
}

/**
 * openInsightClaimConflict opens the pending claim that states a row count the
 * table disagrees with: the same drawer, carrying the advisory marker.
 */
export async function openInsightClaimConflict(page: Page): Promise<void> {
  await openInsightReviewClaim(page, /inventory_levels holds 1140 rows/);
}

/**
 * openInsightNoRowEstimate opens a pending claim whose entity resolves on a
 * connection that does not estimate row counts: the reviewer learns the entity
 * exists and is queryable, and no count is claimed on the platform's behalf.
 */
export async function openInsightNoRowEstimate(page: Page): Promise<void> {
  await openInsightReviewClaim(page, /synced by CDC, so late edits appear here first/);
}

/**
 * openKnowledgeGraphCorpus opens the graph and switches it to the whole-corpus
 * overview, where the detected clusters are drawn as regions.
 */
export async function openKnowledgeGraphCorpus(page: Page): Promise<void> {
  await openKnowledgeGraph(page);
  await page
    .getByRole("button", { name: "Whole corpus" })
    .click({ timeout: 10_000 })
    .catch(() => {});
  await page.waitForTimeout(900);
}

/**
 * openResourceDetail opens the revision-trail fixture, filed in Global, which
 * is the only one carrying both a read-activity rollup and a version history.
 */
export async function openResourceDetail(page: Page): Promise<void> {
  await openResourceNamed(page, "SQL Style Guide");
}

/**
 * openResourceLifecycle opens the same page and scrolls its sidebar to the
 * lifecycle panels. Those sit below the fold of that column, so a capture of
 * the page as it opens shows the identity and the content and cannot reach the
 * usage rollup, the version trail, or the prompts attaching the resource --
 * which is what the docs prose beside this image documents.
 */
export async function openResourceLifecycle(page: Page): Promise<void> {
  await openResourceDetail(page);
  // The end of the column rather than the usage rollup: the rollup is already
  // on screen when the page opens, so scrolling to it would produce a second
  // capture identical to the first.
  await page
    .getByTestId("resource-used-by-prompts")
    .scrollIntoViewIfNeeded({ timeout: 10_000 })
    .catch(() => {});
  await page.waitForTimeout(500);
}

/**
 * openResourceMove opens the edit dialog on the resource detail page and picks a
 * top-level folder to move the file into (#1502).
 *
 * The picked folder matters: the destination note only appears once the
 * selection differs from where the file is, and that note -- who will be able to
 * see the file, and that its address changes while the address already written
 * down keeps resolving -- is the whole point of the capture.
 */
export async function openResourceMove(page: Page): Promise<void> {
  // A file in one person's own folder, reached under People, rather than the
  // revision-trail fixture the other captures open: the file this documents is
  // one whose audience is about to widen, and the global fixture is already
  // where the widest move would land.
  await openResourceNamed(page, "Query Templates", "person:marcus-engineer");
  await page.getByRole("button", { name: "Edit" }).first().click({ timeout: 10_000 });
  await page.getByRole("combobox", { name: "Top-level folder" }).click({ timeout: 10_000 });
  await page.getByRole("option", { name: "Global" }).click({ timeout: 10_000 });
  // Waited on rather than timed out: the note appears only once the selection
  // differs from where the file is, so a swallowed click would publish the
  // dialog captioned as a move with no move selected in it.
  await page.getByTestId("library-move-note").waitFor({ state: "visible", timeout: 10_000 });
  await page.waitForTimeout(400);
}

/**
 * openPersonaScopeTab opens the data-engineer persona's top-level folder from
 * the tree (#1872), which is the one the fixtures populate most. Both the user
 * and admin resources captures want it, so it lives here rather than twice in
 * the manifest.
 */
export async function openPersonaScopeTab(page: Page): Promise<void> {
  await openTopLevelFolder(page, "data-engineer");
  await page.waitForTimeout(500);
}

/**
 * openCollectionDetailsDialog opens the admin collection viewer's Edit details
 * form, the only state showing the two fields an admin may correct on a
 * collection owned by someone else (#1292).
 */
export async function openCollectionDetailsDialog(page: Page): Promise<void> {
  await page.getByRole("button", { name: "Edit details" }).click({ timeout: 10_000 });
  await page.getByLabel("Name").waitFor({ state: "visible", timeout: 10_000 });
  await page.waitForTimeout(400);
}

/**
 * frameSidebarSection scrolls a sidebar section so a capture of it begins at
 * the section's own top edge rather than partway through whatever sentence the
 * minimum scroll happened to leave there.
 *
 * `scrollIntoViewIfNeeded` moves the column by the least it can, which put all
 * four registered-table captures in the docs on a sliced line of prose at the
 * top and another at the bottom, and left the register form's own submit
 * control below the frame (#1617). When the section is taller than the column
 * the top boundary cannot be kept, so `mustShow` names the element the capture
 * exists to show and that is brought into frame instead -- and asserted, since
 * a capture whose subject is off-screen is a broken picture that no test would
 * otherwise fail on.
 */
async function frameSidebarSection(page: Page, section: Locator, mustShow?: Locator): Promise<void> {
  await section.waitFor({ state: "visible", timeout: 10_000 });
  await section.evaluate((el) => el.scrollIntoView({ block: "start" }));
  if (!mustShow) {
    await page.waitForTimeout(500);
    return;
  }
  const inFrame = async () =>
    mustShow.evaluate((el) => {
      const box = el.getBoundingClientRect();
      return box.top >= 0 && box.bottom <= window.innerHeight;
    });
  if (!(await inFrame())) {
    await mustShow.evaluate((el) => el.scrollIntoView({ block: "end" }));
  }
  await page.waitForTimeout(500);
  expect(await inFrame(), "the element this capture is of is outside the frame").toBe(true);
}

/**
 * showTablesPanel frames the "Query as a table" section. It sits below the
 * preview in the resource dialog and below the provenance panel in the asset
 * viewer's sidebar, so a capture of either as it opens cannot reach it
 * (#1327). The registration is the substance of the capture, so it is what has
 * to be in frame when the section does not fit the column.
 */
export async function showTablesPanel(page: Page): Promise<void> {
  const panel = page.getByTestId("tables-panel");
  await panel.waitFor({ state: "visible", timeout: 10_000 });
  const registration = page.locator('[data-testid^="table-registration-"]').last();
  const shown = await appears(registration);
  await frameSidebarSection(page, panel, shown ? registration : undefined);
}

/**
 * openAssetTables opens the asset viewer's metadata sidebar and scrolls to the
 * registered-table panel. The sidebar is closed until "Show details" is
 * pressed, so the panel is not merely below the fold -- it is not mounted.
 */
export async function openAssetTables(page: Page): Promise<void> {
  await openAssetProvenance(page);
  await showTablesPanel(page);
}

/**
 * openGlossaryResourceTables opens the CSV resource carrying a stale
 * registration and scrolls to it: the file has a newer revision than the table
 * points at, which is the one state a reader cannot discover from the rows.
 */
export async function openGlossaryResourceTables(page: Page): Promise<void> {
  await openResourceNamed(page, "Business Glossary Export");
  await showTablesPanel(page);
}

/**
 * openTableRegisterForm opens the register form on that same page: which
 * connection the table is created on, and what it is called.
 */
export async function openTableRegisterForm(page: Page): Promise<void> {
  await openGlossaryResourceTables(page);
  await page.getByRole("button", { name: "Register", exact: true }).first().click({ timeout: 10_000 });
  await page.getByLabel("Connection").waitFor({ state: "visible", timeout: 10_000 });
  // The control that submits the form is what a capture of a form has to
  // contain, and it is the last thing in it (#1617).
  await frameSidebarSection(
    page,
    page.getByTestId("tables-panel"),
    page.getByRole("button", { name: "Register", exact: true }).last(),
  );
}

/**
 * openStoreListResourceTables opens the CSV resource whose cells carry line
 * breaks -- a multi-line store address in one cell -- and scrolls to its
 * registered-table panel (#1441).
 */
export async function openStoreListResourceTables(page: Page): Promise<void> {
  // Filed in one person's own folder, which an administrator reaches under People.
  await openResourceNamed(page, "Store List", "person:david-director");
  await showTablesPanel(page);
}

/**
 * openTableRepairOffer submits the register form over that file and stops on
 * the refusal: what is wrong with the file, and the control that corrects it.
 * It is the state a person meets when their spreadsheet export cannot be read
 * as a table the way it is stored (#1441).
 */
export async function openTableRepairOffer(page: Page): Promise<void> {
  await openStoreListResourceTables(page);
  await page.getByRole("button", { name: "Register", exact: true }).first().click({ timeout: 10_000 });
  await page.getByLabel("Connection").waitFor({ state: "visible", timeout: 10_000 });
  await page.getByRole("button", { name: "Register", exact: true }).last().click({ timeout: 10_000 });
  await page.getByTestId("table-repair-button").waitFor({ state: "visible", timeout: 10_000 });
  // The refusal and the offer of the correction, whole: this capture is read
  // for the sentence saying what is wrong with the file.
  await frameSidebarSection(
    page,
    page.getByTestId("tables-panel"),
    page.getByTestId("table-register-error"),
  );
}

/**
 * openTableRepaired takes the offer and stops on what the correction changed:
 * the file has a new version, which outlives the registration that caused it.
 */
export async function openTableRepaired(page: Page): Promise<void> {
  await openTableRepairOffer(page);
  await page.getByTestId("table-repair-button").click({ timeout: 10_000 });
  await page.getByTestId("table-repair-notice").waitFor({ state: "visible", timeout: 10_000 });
  await frameSidebarSection(
    page,
    page.getByTestId("tables-panel"),
    page.locator('[data-testid^="table-registration-"]').last(),
  );
}

/**
 * openCorrectedVersion scrolls the same page to the version history, where the
 * correction is recorded: the new version carries the description of what
 * changed, and the version below it -- the bytes its owner uploaded -- has none
 * (#1450).
 */
export async function openCorrectedVersion(page: Page): Promise<void> {
  await openTableRepaired(page);
  await frameSidebarSection(page, page.getByTestId("resource-versions"));
  // Waited on rather than timed out: a swallowed scroll would ship an
  // un-scrolled page captioned as the version history, and a panel that
  // rendered without the summary is the defect this capture documents.
  await page
    .getByTestId("resource-version-summary-2")
    .waitFor({ state: "visible", timeout: 10_000 });
  await page.waitForTimeout(300);
}
