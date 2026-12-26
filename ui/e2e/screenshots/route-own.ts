import type { Page } from "@playwright/test";

import { type ScreenshotRoute } from "./route-types";

const press = (page: Page, name: string | RegExp) => page.getByRole("button", { name }).first().click();
const SETTINGS = "/portal/settings";
const PROFILE = "/portal/profile";

/** What a person sets for themselves, who the portal has signed in (#3433, #3434), and the page in place of a section they do not have. */
export const ownRoutes: ScreenshotRoute[] = [
  { slug: "settings", path: SETTINGS, category: "user" },
  { slug: "settings-make-key", path: SETTINGS, category: "user", beforeCapture: (page) => press(page, "New API key…") },
  {
    slug: "settings-new-key",
    path: SETTINGS,
    category: "user",
    beforeCapture: async (page) => {
      await press(page, "New API key…");
      await page.getByRole("textbox", { name: "Name" }).fill("Planning sheet");
      await press(page, "Create key");
      await page.getByRole("dialog", { name: "Your new API key" }).waitFor();
    },
  },
  { slug: "settings-revoke", path: SETTINGS, category: "user", beforeCapture: (page) => press(page, "Revoke Nightly copy to the archive") },
  { slug: "profile", path: PROFILE, category: "user" },
  { slug: "profile-details", path: PROFILE, category: "user", beforeCapture: (page) => press(page, "Show support details") },
  { slug: "profile-password", path: PROFILE, category: "user", beforeCapture: (page) => press(page, "Enter password…") },
  {
    slug: "section-not-yours",
    path: "/portal/automations",
    category: "user",
    beforeCapture: async (page) => {
      await page.evaluate(() => {
        localStorage.setItem("mock-persona", "analyst");
        localStorage.setItem("mock-portal", JSON.stringify({ automations: false }));
      });
      await page.reload();
      await page.getByRole("heading", { name: "You do not have access to Automations" }).waitFor();
    },
    afterCapture: (page) =>
      page.evaluate(() => {
        localStorage.removeItem("mock-persona");
        localStorage.removeItem("mock-portal");
      }),
  },
];
