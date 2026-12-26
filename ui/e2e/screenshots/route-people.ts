import { type Page } from "@playwright/test";
import type { ScreenshotRoute } from "./route-types";

// People and access in the administration: Users, Personas, Keys, OAuth
// clients and Secrets (#3479 to #3489), with every tab, sheet and question.

type Act = (page: Page) => Promise<void>;

const dialog = (page: Page) => page.getByRole("dialog").first().waitFor();
/** Presses a button, and waits for the window that it opens. */
const press = (name: string | RegExp): Act => async (page) => {
  await page.getByRole("main").getByRole("button", { name }).first().click();
  await dialog(page);
};
/** Chooses something from the menu of a row or of the page. */
const choose = (menu: string | RegExp, item: string | RegExp): Act => async (page) => {
  await page.getByRole("button", { name: menu }).first().click();
  await page.getByRole("menuitem", { name: item }).click();
  await dialog(page);
};
/** Opens the sheet of a row. */
const openRow = (name: string | RegExp): Act => async (page) => {
  await page.getByRole("main").getByRole("link", { name }).first().click();
  await dialog(page);
};
const shot = (slug: string, path: string, beforeCapture?: Act): ScreenshotRoute => ({ slug: `admin-${slug}`, path: `/portal/admin/${path}`, category: "admin", beforeCapture });

const DAVID = "users/david.park%40example.com";
const users = [
  shot("users", "users"),
  shot("users-add", "users", press("Add users")),
  shot("users-no-access", "users?q=park", choose("Actions for David Park", "Set to No access…")),
  shot("user", "users/sarah.chen%40example.com"),
  shot("user-use", DAVID, async (page) => {
    await page.getByRole("button", { name: "Find out if they can use something" }).click();
    await page.getByRole("list").filter({ hasText: "trino_query" }).first().waitFor();
  }),
  shot("user-add-personas", DAVID, press("Add personas")),
  shot("user-add-role", DAVID, press("Add a role")),
  shot("user-add-address", DAVID, press("Add an email address")),
  shot("user-remove-persona", DAVID, press("Remove the persona Inventory Analyst")),
];

const ONE = "personas/data-engineer";
const personas = [
  shot("personas", "personas"),
  shot("persona-create", "personas", press("New persona")),
  shot("persona-delete", "personas", choose("Actions for Seasonal staff", "Delete…")),
  shot("persona-compare", "personas/compare?a=data-engineer&b=store-manager"),
  shot("persona", ONE),
  shot("persona-change", ONE, press("Change the name, description and for whom it is")),
  shot("persona-roles", ONE, press("Change the roles that give it")),
  shot("persona-order", ONE, press("Change the order")),
  shot("persona-people", `${ONE}/people`),
  shot("persona-people-add", `${ONE}/people`, press("Add people")),
  shot("persona-instructions", `${ONE}/instructions`),
  shot("persona-instructions-write", `${ONE}/instructions`, async (page) => {
    await page.getByRole("button", { name: "Change: Agent Instructions" }).click();
    await page.getByRole("button", { name: "Cancel" }).waitFor();
  }),
  shot("persona-tools", `${ONE}/tools`),
  shot("persona-tools-changed", `${ONE}/tools`, async (page) => {
    await page.getByRole("button", { name: /^Databases/ }).click();
    await page.getByRole("radiogroup", { name: "Rule for Browse the warehouse" }).getByText("Deny", { exact: true }).click();
    await page.getByRole("button", { name: "Show what changes" }).click();
  }),
  shot("persona-pattern", `${ONE}/tools`, press("Add a pattern")),
  shot("persona-api-routes", "personas/finance-executive/api"),
  shot("persona-api-rule", `${ONE}/api`, press("Add a rule")),
  shot("persona-portal", `${ONE}/portal`),
  shot("persona-summary", `${ONE}/portal`, async (page) => {
    await page.getByRole("radiogroup", { name: "Knowledge" }).or(page.getByRole("combobox", { name: "Knowledge" })).first().waitFor();
    await page.getByText("What the persona allows", { exact: true }).scrollIntoViewIfNeeded();
  }),
  shot("persona-external", "personas/delivery-partner/portal"),
];

const keys = [
  shot("keys", "keys"),
  shot("key-create", "keys", press("New key")),
  shot("key", "keys?q=Nightly%20export", openRow(/^Nightly export/)),
  shot("key-delete", "keys?q=Nightly%20export", choose("Actions for Nightly export", "Delete…")),
];

const clients = [
  shot("oauth-clients", "oauth-clients"),
  shot("oauth-client", "oauth-clients?q=gemini", openRow(/^Gemini/)),
  shot("oauth-client-new", "oauth-clients", press("Register a client")),
  shot("oauth-client-revoke", "oauth-clients?q=gemini", choose("Actions for Gemini", "Revoke…")),
];

const secrets = [
  shot("secrets", "secrets"),
  shot("secret-edit", "secrets/portal_password"),
  shot("secret-new", "secrets/new"),
  shot("secret-waiting", "secrets/acme-shipping-key"),
  shot("secret-destination", "secrets/shop-key", press("Change where it may be sent")),
  shot("secret-who", "secrets/shop-key", press("Change who can use it")),
];

export const accessRoutes: ScreenshotRoute[] = [...users, ...personas, ...keys, ...clients, ...secrets];
