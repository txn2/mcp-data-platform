import { ROW_LINK } from "./route-actions";
import { type Page } from "@playwright/test";
import type { ScreenshotRoute } from "./route-types";

// The Change Log (#3447): the list, one change of each sort beside it, and the
// question before an earlier text is used again.

const PATH = "/portal/admin/changelog";
const openChange = (name: string) => async (page: Page) => {
  await page.locator(ROW_LINK).filter({ has: page.getByText(name, { exact: true }) }).first().click();
  await page.getByRole("dialog").getByRole("heading", { name, exact: true }).waitFor();
};

export const changeLogRoutes: ScreenshotRoute[] = [
  { slug: "admin-changelog", path: PATH, category: "admin", waitFor: "text=receipts-archive" },
  { slug: "admin-changelog-text", path: PATH, category: "admin", beforeCapture: openChange("Agent instructions") },
  { slug: "admin-changelog-setting", path: PATH, category: "admin", beforeCapture: openChange("Email") },
  { slug: "admin-changelog-hidden-tools", path: PATH, category: "admin", beforeCapture: openChange("Hidden tools") },
  {
    slug: "admin-changelog-use-again",
    path: PATH,
    category: "admin",
    beforeCapture: async (page) => {
      await openChange("Agent instructions")(page);
      await page.getByRole("button", { name: "Restore the previous text…" }).click();
      await page.getByRole("button", { name: "Restore text", exact: true }).waitFor();
    },
  },
];
