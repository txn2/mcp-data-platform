import type { Page } from "@playwright/test";

import { type ScreenshotRoute } from "./route-types";

// Sites (#3378 to #3398) and the domains of all of them (#3453): each page,
// tab and window, in the states a reader meets most.

const SITE = "/portal/sites/marketing";
const BRANCH = "/portal/sites/marketing-new-look";
const DOMAINS = "/portal/admin/domains";

const site = (slug: string, path: string, beforeCapture?: ScreenshotRoute["beforeCapture"]): ScreenshotRoute => ({ slug, path, category: "user", beforeCapture });
const domains = (slug: string, search = "", beforeCapture?: ScreenshotRoute["beforeCapture"]): ScreenshotRoute => ({ slug, path: `${DOMAINS}${search}`, category: "admin", beforeCapture });

/** Opens a window with a button of the page. */
const inWindow = (name: string | RegExp) => async (page: Page) => {
  await page.getByRole("button", { name }).first().click();
  await page.getByRole("dialog").first().waitFor();
};

/** Opens a window from a menu. */
const fromMenu = (menu: string, item: string | RegExp) => async (page: Page) => {
  await page.getByRole("button", { name: menu, exact: true }).first().click();
  await page.getByRole("menuitem", { name: item }).click();
  await page.getByRole("dialog").first().waitFor();
};

/** Opens a window from the settings of an environment. */
const fromSettings = (name: RegExp) => async (page: Page) => {
  await fromMenu("More actions for prod", "Settings…")(page);
  await page.getByRole("button", { name }).click();
  await page.getByRole("dialog").getByRole("button", { name: /^(Save|Request approval)$/ }).waitFor();
};

/** Another state of the mock server, for this picture only. */
const inState = (route: ScreenshotRoute, key: string, value: string): ScreenshotRoute => ({
  ...route,
  beforeCapture: async (page) => {
    await page.evaluate(([k, v]) => localStorage.setItem(k!, v!), [key, value]);
    await page.reload();
    await page.getByRole("heading").first().waitFor();
    await route.beforeCapture?.(page);
  },
  afterCapture: (page) => page.evaluate((k) => localStorage.removeItem(k), key),
});

/** Takes a picture of the start page of dev, and waits for what was found. */
const pictureTaken = async (page: Page) => {
  await fromMenu("More actions for dev", "Take a screenshot…")(page);
  await page.getByRole("button", { name: "Take screenshot" }).click();
  await page.getByRole("dialog", { name: /^Screenshot of/ }).waitFor({ timeout: 20_000 });
};

/** Checks a list that has a page, a redirect and what is not there. */
const addressesChecked = async (page: Page) => {
  await fromMenu("More actions for prod", "Check a list of addresses…")(page);
  await page.getByLabel(/^Addresses, one per line/).fill("/\n/about\n/shop.html\n/nowhere");
  await page.getByRole("button", { name: "Check addresses" }).click();
  await page.getByText(/^\d+ of 4 addresses (is|are) not found$/).first().waitFor({ timeout: 20_000 });
};

export const siteRoutes: ScreenshotRoute[] = [
  site("sites", "/portal/sites"),
  site("sites-attention", "/portal/sites?f.attention=yes"),
  site("sites-pictures", "/portal/sites?layout=pictures"),
  site("sites-by-project", "/portal/sites?group=project"),
  inState(site("sites-empty", "/portal/sites"), "mock-sites", "empty"),
  inState(site("sites-previews-off", "/portal/sites"), "mock-sites", "no-domain"),
  site("site-new", "/portal/sites", inWindow("New site")),

  site("site-environments", SITE),
  site("site-environments-offline", "/portal/sites/spring-sale"),
  site("site-environments-redirect", "/portal/sites/old-shop"),
  site("site-first-steps", "/portal/sites/careers"),
  site("site-about-edit", SITE, inWindow("Edit description and owner")),
  site("site-copy-of", SITE, fromMenu("More actions", /^Duplicate site…/)),
  site("site-delete", SITE, fromMenu("More actions", /^Delete/)),
  site("site-publish", SITE, inWindow("Publish files…")),
  site("site-copy-website", SITE, fromMenu("More actions", /^Copy an existing website…/)),
  site("site-promote", SITE, inWindow(/^Promote release 41 to prod/)),
  site("site-rollback", SITE, fromMenu("More actions for prod", "Roll back…")),
  site("site-offline", SITE, fromMenu("More actions for prod", "Take offline…")),
  site("site-redirect", SITE, fromMenu("More actions for prod", "Redirect to another website…")),
  site("site-environment-add", SITE, inWindow("Add environment…")),
  site("site-environment-rename", SITE, fromMenu("More actions for stage", "Rename…")),
  site("site-environment-remove", SITE, fromMenu("More actions for stage", "Remove…")),
  site("site-main-address", SITE, inWindow("Change main address")),
  site("site-settings", SITE, fromMenu("More actions for prod", "Settings…")),
  site("site-settings-open", SITE, fromSettings(/Visible to$/)),
  site("site-settings-releases", SITE, fromSettings(/Releases to keep$/)),
  site("site-capture", SITE, fromMenu("More actions for dev", "Take a screenshot…")),
  site("site-capture-result", SITE, pictureTaken),
  site("site-addresses", SITE, fromMenu("More actions for prod", "Check a list of addresses…")),
  site("site-addresses-result", SITE, addressesChecked),

  site("site-files", `${SITE}/files`),
  site("site-files-upload", `${SITE}/files`, inWindow("Upload…")),
  site("site-files-new", `${SITE}/files`, inWindow("New file…")),
  site("site-file", `${SITE}/file/index.html`),
  site("site-file-move", `${SITE}/files`, fromMenu("More actions for contact.html", "Rename or move…")),
  site("site-file-delete", `${SITE}/files`, fromMenu("More actions for contact.html", "Delete…")),

  site("site-media", `${SITE}/media`),
  site("site-media-add", `${SITE}/media`, inWindow(/^Add folder/)),
  site("site-media-remove", `${SITE}/media`, fromMenu("More actions for /photos/", "Remove from site…")),

  site("site-releases", `${SITE}/releases`),
  site("site-release", `${SITE}/releases/42`),
  site("site-release-deleted", `${SITE}/releases/12`),
  site("site-release-download", `${SITE}/releases/42`, fromMenu("More actions for release 42", "Download…")),
  site("site-release-compare", `${SITE}/releases/42`, inWindow(/^Compared with release 41/)),
  site("site-release-change", `${SITE}/releases/42`, inWindow(/^index\.html/)),
  site("site-release-typecheck-errors", `${SITE}/releases/40`),
  site("site-release-typecheck-clean", `${SITE}/releases/41`),
  site("site-release-typecheck-waiting", `${SITE}/releases/36`),
  site("site-release-typecheck-over-limit", `${SITE}/releases/38`),
  site("site-release-typecheck-unsupported", `${SITE}/releases/39`),

  site("site-branches", `${SITE}/branches`),
  site("site-branch-new", `${SITE}/branches`, inWindow(/^New branch/)),
  site("site-release-new", `${BRANCH}/release`),
  site("site-branch-compare", `${BRANCH}/release`, inWindow(/^Compare… ?index\.html/)),
  site("site-branch-old-link", `${BRANCH}/release`, inWindow(/^Choose… ?\/jobs/)),
  site("site-branch-release", `${BRANCH}/release`, inWindow("Release into marketing…")),
  site("site-branch-close", BRANCH, inWindow("Close branch…")),

  site("site-access", `${SITE}/access`),
  site("site-share", `${SITE}/access`, inWindow("Share…")),
  site("site-access-check", `${SITE}/access`, inWindow("Check access…")),
  site("site-access-change", `${SITE}/access`, fromMenu("More actions for Amanda Lee", "Change access…")),
  site("site-access-remove", `${SITE}/access`, fromMenu("More actions for Priya Patel", "Remove access…")),

  site("site-domains", `${SITE}/domains`),
  site("site-domain-add", `${SITE}/domains`, inWindow("Add domain…")),
  site("site-domain-public", `${SITE}/domains`, fromMenu("Actions for preview.example.com", "Make public…")),
  site("site-domain-remove", `${SITE}/domains`, fromMenu("Actions for spring.example.com", "Remove…")),

  site("site-traffic", `${SITE}/traffic`),
  inState(site("site-traffic-failing", `${SITE}/traffic`), "mock-traffic", "failing"),
  inState(site("site-traffic-off", `${SITE}/traffic`), "mock-traffic", "off"),
  site("site-history", `${SITE}/history`),

  domains("admin-domains"),
  domains("admin-domains-attention", "?f.attention=yes"),
  domains("admin-domains-addresses", "?show=addresses"),
  domains("admin-domains-panel", "?open=spring.example.com"),
  domains("admin-domains-add", "", inWindow("Add domain")),
  domains("admin-domains-remove", "", fromMenu("Actions for spring.example.com", "Remove…")),
  inState(domains("admin-domains-unknown"), "mock-domains", "no-record"),
];
