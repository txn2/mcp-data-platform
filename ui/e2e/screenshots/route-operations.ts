import { ROW_LINK } from "./route-actions";
import { type Page } from "@playwright/test";
import type { ScreenshotRoute } from "./route-types";

// The Dashboard (#3435 to #3440), the tools (#3441 to #3444) and the two texts
// that assistants read (#3445, #3446): each tab, and what opens over it.

const DASHBOARD = "/portal/admin";
const TOOLS = "/portal/admin/tools";

/** Presses one button of the page, and waits for what it opens. */
const over = (role: "button" | "link", name: string | RegExp) => async (page: Page) => {
  await page.getByRole("main").getByRole(role, { name }).first().click();
  await page.getByRole("dialog").waitFor();
};

async function choose(page: Page, menu: string | RegExp, item: string) {
  await page.getByRole("main").getByRole("button", { name: menu }).first().click();
  await page.getByRole("menuitem", { name: item }).click();
  await page.getByRole("dialog").waitFor();
}

async function runQuery(page: Page) {
  await page.getByRole("textbox", { name: "SQL" }).fill("SELECT r.name AS region, sum(o.total) AS revenue\nFROM warehouse.sales.orders AS o\nJOIN warehouse.sales.regions AS r ON r.id = o.region_id\nGROUP BY r.name");
  await page.getByRole("button", { name: "Run", exact: true }).click();
  await page.getByRole("region", { name: "Answer" }).getByText("Worked").waitFor();
}

export const dashboardRoutes: ScreenshotRoute[] = [
  { slug: "admin-dashboard", path: DASHBOARD, category: "admin" },
  { slug: "admin-audit-mcp", path: "/portal/admin/audit", category: "admin" },
  { slug: "admin-audit-apigateway", path: `${DASHBOARD}/audit/api`, category: "admin" },
  { slug: "admin-audit-apigateway-connection", path: `${DASHBOARD}/audit/api/acme-billing-api`, category: "admin" },
  { slug: "admin-audit-health", path: `${DASHBOARD}/audit/health`, category: "admin" },
  { slug: "admin-audit-indexing", path: `${DASHBOARD}/audit/indexing`, category: "admin" },
  { slug: "admin-audit-indexing-remove", path: `${DASHBOARD}/audit/indexing`, category: "admin", beforeCapture: (page) => choose(page, "More for Query playbook for 2026.pdf", "Take it off this list…") },
  { slug: "admin-audit-events", path: `${DASHBOARD}/audit/events`, category: "admin" },
  {
    slug: "admin-audit-event-detail",
    path: `${DASHBOARD}/audit/events`,
    category: "admin",
    beforeCapture: async (page) => {
      await page.locator(ROW_LINK).first().click();
      await page.getByRole("dialog").getByText("About this call").waitFor();
    },
  },
  { slug: "admin-audit-delivery", path: `${DASHBOARD}/audit/delivery`, category: "admin" },
  {
    slug: "admin-audit-delivery-message",
    path: `${DASHBOARD}/audit/delivery`,
    category: "admin",
    beforeCapture: async (page) => {
      await page.locator(ROW_LINK).first().click();
      await page.getByRole("dialog").waitFor();
    },
  },
  { slug: "admin-audit-delivery-again", path: `${DASHBOARD}/audit/delivery`, category: "admin", beforeCapture: over("button", "Send them again…") },
];

export const toolRoutes: ScreenshotRoute[] = [
  { slug: "admin-tools", path: TOOLS, category: "admin" },
  { slug: "admin-tools-overview", path: `${TOOLS}/trino_query`, category: "admin" },
  { slug: "admin-tools-tryit", path: `${TOOLS}/trino_query/try`, category: "admin", beforeCapture: runQuery },
  {
    slug: "admin-tools-tryit-persona",
    path: `${TOOLS}/shop__cancel_order/try`,
    category: "admin",
    beforeCapture: async (page) => {
      await page.getByRole("textbox", { name: "Order" }).fill("10482");
      await page.getByRole("combobox", { name: /^Run as/ }).click();
      await page.getByRole("option", { name: /Store Manager/ }).click();
      await over("button", "Run…")(page);
    },
  },
  { slug: "admin-tools-activity", path: `${TOOLS}/trino_query/activity`, category: "admin" },
  { slug: "admin-tools-visibility", path: `${TOOLS}/trino_query/visibility`, category: "admin" },
  { slug: "admin-tools-enrichment", path: `${TOOLS}/calendar__get_event/enrichment`, category: "admin" },
];

export const platformTextRoutes: ScreenshotRoute[] = [
  { slug: "admin-description", path: "/portal/admin/description", category: "admin" },
  { slug: "admin-agent-instructions", path: "/portal/admin/agent-instructions", category: "admin" },
  { slug: "admin-agent-instructions-whole", path: "/portal/admin/agent-instructions", category: "admin", beforeCapture: over("button", "See the whole text") },
  {
    slug: "admin-agent-instructions-version",
    path: "/portal/admin/agent-instructions",
    category: "admin",
    beforeCapture: async (page) => {
      await page.getByRole("button", { name: /^Read the version/ }).first().click();
      await page.getByRole("dialog").waitFor();
    },
  },
];
