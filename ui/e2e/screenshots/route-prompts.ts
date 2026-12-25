import type { Page } from "@playwright/test";

import { type ScreenshotRoute } from "./route-types";

// Prompts (#3426 to #3429, #3451): each page, tab and sheet.

const press = (name: string | RegExp) => async (page: Page) => {
  await page.getByRole("button", { name }).first().click();
};
const inSheet = (name: string | RegExp) => async (page: Page) => {
  await press(name)(page);
  await page.getByRole("dialog").waitFor();
};
const fromMenu = (menu: string | RegExp, item: string) => async (page: Page) => {
  await press(menu)(page);
  await page.getByRole("menuitem", { name: item }).click();
  await page.getByRole("dialog").waitFor();
};

const LIST = "/portal/prompts";
const MINE = `${LIST}/prompt-010`;
const LIBRARY = `${LIST}/prompt-003`;
const MORE = /^More for/;

export const promptUserRoutes: ScreenshotRoute[] = [
  { slug: "prompts", path: LIST, category: "user" },
  { slug: "prompts-library", path: `${LIST}?tab=library`, category: "user" },
  { slug: "prompt-collections", path: `${LIST}?tab=collections`, category: "user" },
  { slug: "prompt-collection-create", path: `${LIST}?tab=collections`, category: "user", beforeCapture: inSheet("New collection") },
  { slug: "prompts-move", path: LIST, category: "user", beforeCapture: fromMenu("Actions for Answer a complaint", "Move to a collection…") },
  { slug: "prompt-create", path: `${LIST}/new`, category: "user" },
  { slug: "prompt-edit", path: `${MINE}/edit`, category: "user" },
  { slug: "prompt-insert-value", path: `${MINE}/edit`, category: "user", beforeCapture: inSheet("Insert a value…") },
  { slug: "prompt-view", path: MINE, category: "user" },
  { slug: "prompt-attach", path: MINE, category: "user", beforeCapture: inSheet("Attach files") },
  { slug: "prompt-offer", path: MINE, category: "user", beforeCapture: fromMenu(MORE, "Offer it to others…") },
  { slug: "prompt-delete", path: MINE, category: "user", beforeCapture: fromMenu(MORE, "Delete…") },
  { slug: "prompt-view-library", path: LIBRARY, category: "user" },
  { slug: "prompt-version-diff", path: LIBRARY, category: "user", beforeCapture: inSheet(/^Compare/) },
];

const ALL = "/portal/admin/prompts";
const ONE = "Actions for Explain a table";

export const promptAdminRoutes: ScreenshotRoute[] = [
  { slug: "admin-prompts", path: ALL, category: "admin" },
  { slug: "admin-prompt-requests", path: `${ALL}?show=requests`, category: "admin" },
  { slug: "admin-prompt-request", path: `${ALL}?show=requests&open=prompt-012`, category: "admin" },
  { slug: "admin-prompt-request-text", path: `${ALL}?show=requests&open=prompt-003`, category: "admin" },
  { slug: "admin-prompt-owner", path: ALL, category: "admin", beforeCapture: fromMenu(ONE, "Change the owner…") },
  { slug: "admin-prompt-people", path: ALL, category: "admin", beforeCapture: fromMenu(ONE, "Change who can use it…") },
  { slug: "admin-prompt-replace", path: ALL, category: "admin", beforeCapture: fromMenu(ONE, "Replace with another prompt…") },
  { slug: "admin-prompt-delete", path: ALL, category: "admin", beforeCapture: fromMenu(ONE, "Delete…") },
  { slug: "admin-prompt-create", path: `${ALL}/new`, category: "admin" },
];
