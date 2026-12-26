import type { Page } from "@playwright/test";

import { type ScreenshotRoute } from "./route-types";

// Knowledge (#3333 to #3348) and the administrators' data catalog (#3454 to
// #3456): each page, tab, sheet and form, in the states a reader meets most.

/** Waits for the page that is meant: an address that is no longer known shows another one. */
const showing = (heading: string | RegExp) => async (page: Page) => {
  await page.getByRole("heading", { level: 1, name: heading }).waitFor();
};
const onTab = (name: string) => async (page: Page) => {
  await page.getByRole("tab", { name, selected: true }).first().waitFor();
};
/** One list of the catalog. They all stand under one tab. */
const listing = (name: string) => async (page: Page) => {
  await page.getByRole("heading", { level: 2, name, exact: true }).waitFor({ state: "attached" });
};
/** A phone starts with the table. */
const drawn = async (page: Page) => {
  await page.getByRole("group", { name: /as a drawing/ }).or(page.getByRole("table")).first().waitFor();
};
const press = (name: string | RegExp) => async (page: Page) => {
  await page.getByRole("button", { name }).first().click();
};
const inForm = (name: string | RegExp) => async (page: Page) => {
  await press(name)(page);
  await page.getByRole("dialog").waitFor();
};
const fromMenu = (menu: string | RegExp, item: string | RegExp) => async (page: Page) => {
  await press(menu)(page);
  await page.getByRole("menuitem", { name: item }).click();
  await page.getByRole("dialog").waitFor();
};

const describing = (column: string) => async (page: Page) => {
  await press(`Describe ${column}`)(page);
  await page.locator(`[data-column="${column}"] textarea`).waitFor();
};

const RECEIPTS = `ref=${encodeURIComponent("mcp:dataset:(trino,acme-warehouse,iceberg.retail.receipts_daily)")}`;
const definition = (reference: string) => `/portal/knowledge/catalog?ref=${encodeURIComponent(reference)}`;

export const knowledgeRoutes: ScreenshotRoute[] = [
  { slug: "knowledge", path: "/portal/knowledge", category: "user" },
  { slug: "knowledge-knowledge", path: "/portal/knowledge?q=revenue", category: "user" },
  { slug: "knowledge-pages", path: "/portal/knowledge/pages", category: "user", beforeCapture: onTab("Pages") },
  { slug: "knowledge-page", path: "/portal/knowledge/pages/kp-seed-1", category: "user", beforeCapture: showing("Fiscal Calendar") },
  { slug: "knowledge-page-edit", path: "/portal/knowledge/pages/kp-seed-1/edit", category: "user", beforeCapture: showing("Edit “Fiscal Calendar”") },
  { slug: "knowledge-new", path: "/portal/knowledge/new", category: "user", beforeCapture: showing("New page") },
  { slug: "knowledge-trash", path: "/portal/knowledge/trash", category: "user", beforeCapture: onTab("Pages") },
  { slug: "knowledge-graph-start", path: "/portal/knowledge/graph", category: "user", beforeCapture: async (page) => { await page.getByText("Choose something to start with").waitFor(); } },
  { slug: "knowledge-graph", path: `/portal/knowledge/graph?around=${encodeURIComponent("mcp:knowledge_page:kp-returns")}`, category: "user", beforeCapture: drawn },
  { slug: "knowledge-graph-corpus", path: "/portal/knowledge/graph?show=all", category: "user", beforeCapture: drawn },
  { slug: "knowledge-insights", path: "/portal/knowledge/insights", category: "user", beforeCapture: onTab("Insights") },
  { slug: "knowledge-review", path: "/portal/knowledge/insights?of=review", category: "user", beforeCapture: onTab("Insights") },
  { slug: "knowledge-changes", path: "/portal/knowledge/changes", category: "user", beforeCapture: onTab("Changesets") },
  { slug: "knowledge-change", path: "/portal/knowledge/changes/change-3", category: "user", beforeCapture: showing("Returns without a receipt: new page") },
  { slug: "knowledge-memory", path: "/portal/knowledge/memory", category: "user", beforeCapture: onTab("Memory") },
  { slug: "knowledge-memory-open", path: "/portal/knowledge/memory/memory-3", category: "user", beforeCapture: showing("What your assistant remembers") },
  { slug: "knowledge-catalog", path: "/portal/knowledge/catalog", category: "user", beforeCapture: listing("Tables") },
  { slug: "knowledge-catalog-dataset", path: `/portal/knowledge/catalog?${RECEIPTS}`, category: "user", beforeCapture: showing("receipts_daily") },
  { slug: "knowledge-catalog-column-edit", path: `/portal/knowledge/catalog?${RECEIPTS}`, category: "user", beforeCapture: describing("amount") },
  { slug: "knowledge-catalog-glossary", path: "/portal/knowledge/catalog/glossary", category: "user", beforeCapture: listing("Glossary") },
  { slug: "knowledge-catalog-glossary-term", path: definition("mcp:glossary_term:t1"), category: "user", beforeCapture: showing("Revenue") },
  { slug: "knowledge-catalog-tags", path: "/portal/knowledge/catalog/tags", category: "user", beforeCapture: listing("Tags") },
  { slug: "knowledge-catalog-domains", path: "/portal/knowledge/catalog/domains", category: "user", beforeCapture: listing("Domains") },
  { slug: "knowledge-catalog-data-products", path: "/portal/knowledge/catalog/data-products", category: "user", beforeCapture: listing("Data products") },
];

const CATALOG = "/portal/admin/catalog";

export const adminKnowledgeRoutes: ScreenshotRoute[] = [
  // A claim beside what the portal knows of its tables now.
  { slug: "knowledge-insight-detail", path: "/portal/knowledge/insights/insight-1?of=review", category: "admin", beforeCapture: showing(/^The column amount/) },
  { slug: "knowledge-insight-observed", path: "/portal/knowledge/insights/insight-2?of=review", category: "admin", beforeCapture: showing(/^Store 17/) },
  { slug: "knowledge-insight-conflict", path: "/portal/knowledge/insights/insight-3?of=review", category: "admin", beforeCapture: showing(/^Forty-one stores/) },
  { slug: "knowledge-insight-no-estimate", path: "/portal/knowledge/insights/insight-6?of=review", category: "admin", beforeCapture: showing(/^The number of receipts/) },
  { slug: "admin-catalog", path: CATALOG, category: "admin" },
  { slug: "admin-catalog-scan", path: `${CATALOG}?open=trino/acme-warehouse`, category: "admin" },
  { slug: "admin-catalog-settings", path: `${CATALOG}/settings`, category: "admin" },
  { slug: "admin-catalog-leave-out", path: `${CATALOG}/settings`, category: "admin", beforeCapture: inForm("Leave something out…") },
  { slug: "admin-catalog-how-often", path: `${CATALOG}/settings`, category: "admin", beforeCapture: inForm("Change how often scans run") },
  { slug: "admin-catalog-documents", path: `${CATALOG}/descriptions`, category: "admin" },
  { slug: "admin-catalog-document", path: `${CATALOG}/descriptions?open=description-1`, category: "admin" },
  { slug: "admin-catalog-import", path: `${CATALOG}/import`, category: "admin" },
  { slug: "admin-catalog-import-open", path: `${CATALOG}/import?open=import-2`, category: "admin" },
  { slug: "admin-catalog-import-new", path: `${CATALOG}/import`, category: "admin", beforeCapture: inForm("Import from DataHub…") },
  { slug: "admin-catalog-import-again", path: `${CATALOG}/import`, category: "admin", beforeCapture: fromMenu(/^Actions for datahub-test/, "Import again…") },
];
