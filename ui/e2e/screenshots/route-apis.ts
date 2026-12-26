import type { Page } from "@playwright/test";

import { unfold } from "./helpers/opens";
import { type ScreenshotRoute } from "./route-types";

// APIs (#3424, #3425) and API catalogs (#3457 to #3459): each page, tab and
// sheet, in the states a reader meets most.

const press = (name: string | RegExp) => async (page: Page) => {
  await page.getByRole("button", { name }).first().click();
};
const inSheet = (name: string | RegExp) => async (page: Page) => {
  await press(name)(page);
  await page.getByRole("dialog").waitFor();
};
const fromMenu = (item: string) => async (page: Page) => {
  await press("More for this catalog")(page);
  await page.getByRole("menuitem", { name: item }).click();
  await page.getByRole("dialog").waitFor();
};

export const apiBrowserUserRoutes: ScreenshotRoute[] = [
  { slug: "apis-topics", path: "/portal/apis?connection=shop", category: "user" },
  { slug: "apis-search", path: "/portal/apis?connection=shop&q=return", category: "user" },
  { slug: "apis", path: "/portal/apis?connection=acme-billing-api&spec=core&op=listCustomers", category: "user" },
  {
    // The end of the command that a program copies, with the method, the path and the body in it.
    slug: "apis-call-snippet",
    path: "/portal/apis?connection=acme-billing-api&spec=core&op=createCustomer",
    category: "user",
    beforeCapture: async (page) => {
      const command = page.locator("pre", { hasText: "curl -sS" }).first();
      await command.waitFor();
      await command.evaluate((el) => el.scrollIntoView({ block: "end" }));
    },
  },
  { slug: "apis-try", path: "/portal/apis?connection=shop&op=delete_customer", category: "user", beforeCapture: inSheet("Try it…") },
];

const CATALOGS = "/portal/admin/api-catalogs";

export const apiBrowserAdminRoutes: ScreenshotRoute[] = [
  { slug: "admin-apis", path: "/portal/admin/apis?catalog=stripe-api-2025-01&spec=core&op=createCustomer", category: "admin" },
  { slug: "admin-api-catalogs", path: CATALOGS, category: "admin" },
  { slug: "admin-catalog-create", path: CATALOGS, category: "admin", beforeCapture: inSheet("Add an API") },
  { slug: "admin-api-catalog", path: `${CATALOGS}/shop-3`, category: "admin" },
  { slug: "admin-api-catalog-edit", path: `${CATALOGS}/shop-3`, category: "admin", beforeCapture: inSheet("Edit") },
  { slug: "admin-api-catalog-move", path: `${CATALOGS}/shop-3`, category: "admin", beforeCapture: inSheet("Move to another version…") },
  { slug: "admin-api-catalog-delete", path: `${CATALOGS}/shop-3`, category: "admin", beforeCapture: fromMenu("Delete…") },
  { slug: "admin-api-descriptions", path: `${CATALOGS}/shop-3/descriptions`, category: "admin" },
  { slug: "admin-api-descriptions-several", path: `${CATALOGS}/salesforce-rest-2025-01/descriptions`, category: "admin" },
  { slug: "admin-api-description", path: `${CATALOGS}/salesforce-rest-2025-01/descriptions/query`, category: "admin" },
  { slug: "catalog-spec-modal", path: `${CATALOGS}/shop-3/descriptions`, category: "admin", beforeCapture: inSheet("Add an API description") },
  { slug: "admin-api-knowledge", path: `${CATALOGS}/stripe-api-2025-01/knowledge`, category: "admin" },
  { slug: "admin-api-knowledge-edit", path: `${CATALOGS}/stripe-api-2025-01/knowledge`, category: "admin", beforeCapture: async (page) => { await unfold(page); await inSheet("Edit where the knowledge comes from")(page); } },
  { slug: "admin-api-reference", path: "/portal/admin/api-reference", category: "admin" },
  { slug: "admin-api-reference-start", path: "/portal/admin/api-reference?start=", category: "admin" },
  { slug: "admin-api-reference-operation", path: "/portal/admin/api-reference/post.admin.auth.keys", category: "admin" },
  { slug: "admin-api-reference-try", path: "/portal/admin/api-reference/delete.portal.api-keys._name", category: "admin", beforeCapture: inSheet("Try it…") },
];
