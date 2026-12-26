import type { Page } from "@playwright/test";

import { siteRoutes } from "./route-sites";
import { type ScreenshotRoute } from "./route-types";

// Applications (#3366 to #3377) and application databases (#3467 to #3469):
// each page, tab and window, in the states a reader meets most.

const SHOP = "/portal/applications/app-shop";
const WAREHOUSE = "/portal/applications/app-warehouse";

/** Opens a window with a button of the page. */
const inWindow = (name: string | RegExp) => async (page: Page) => {
  await page.getByRole("button", { name }).first().click();
  await page.getByRole("dialog").waitFor();
};

/** Opens a window from a menu. */
const fromMenu = (menu: string, item: string | RegExp) => async (page: Page) => {
  await page.getByRole("button", { name: menu, exact: true }).click();
  await page.getByRole("menuitem", { name: item }).click();
  await page.getByRole("dialog").waitFor();
};

const app = (slug: string, path: string, beforeCapture?: ScreenshotRoute["beforeCapture"]): ScreenshotRoute => ({ slug, path, category: "user", beforeCapture });

/** Runs a move to its end, so that its result is in the picture. */
const released = async (page: Page) => {
  await inWindow("Release…")(page);
  await page.getByRole("dialog").getByRole("button", { name: "Release", exact: true }).click();
  await page.getByText("Release 16 runs in dev").waitFor({ timeout: 20_000 });
};

const DATABASE = "/portal/admin/connections/appdb/acme-shop";
const database = (part: string, search = ""): ScreenshotRoute => ({ slug: `admin-database-${part}`, path: `${DATABASE}/${part}${search}`, category: "admin" });

export const applicationRoutes: ScreenshotRoute[] = [
  app("applications", "/portal/applications"),
  app("applications-by-project", "/portal/applications?group=project"),
  app("application-new", "/portal/applications", inWindow("New application")),
  app("application-import", "/portal/applications", fromMenu("More actions for this list", /^Import an application/)),
  app("application-detail", SHOP),
  app("application-overview", `${SHOP}/overview`),
  app("application-release", SHOP, inWindow("Release…")),
  app("application-released", SHOP, released),
  app("application-promote", `${SHOP}/overview`, inWindow(/^Promote release 15 to prod/)),
  app("application-rollback", `${SHOP}/overview`, fromMenu("More actions for prod", "Roll back…")),
  app("application-add-environment", `${SHOP}/overview`, inWindow("Add environment…")),
  app("application-sign-in", `${SHOP}/overview`, fromMenu("More actions for dev", /^Change sign-in/)),
  app("application-signed-in", `${SHOP}/overview`, fromMenu("More actions for dev", /^Signed-in people/)),
  app("application-prepare-banner", `${WAREHOUSE}/overview`),
  app("application-prepare", `${WAREHOUSE}/overview`, inWindow("Review the changes…")),
  app("application-parts", `${SHOP}/parts`),
  app("application-add-parts", `${SHOP}/parts`, inWindow("Add parts…")),
  app("application-flow-selected", `${SHOP}?show=script:script-001`),
  app("application-flow-large", WAREHOUSE),
  app("application-releases", `${SHOP}/releases`),
  app("application-variables", `${SHOP}/variables`),
  app("application-add-variable", `${SHOP}/variables`, inWindow("Add a variable…")),
  app("application-secrets", `${SHOP}/secrets`),
  database("health"),
  database("migrations", "?schema=shop"),
  database("console"),
  database("maintenance"),
  ...siteRoutes,
];
