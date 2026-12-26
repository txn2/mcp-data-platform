import { type Page } from "@playwright/test";
import { type ScreenshotRoute } from "./route-types";

// Platform feedback (#3498 to #3501): the two lists, how often agents were
// asked, one post, and the sheets that decide about it.

const PATH = "/portal/admin/platform-feedback";

const decide = (item: string) => async (page: Page) => {
  await page.getByRole("button", { name: "Decide" }).click();
  await page.getByRole("menuitem", { name: item }).click();
  await page.getByRole("dialog").waitFor();
};

export const platformFeedbackRoutes: ScreenshotRoute[] = [
  { slug: "admin-platform-feedback", path: PATH, category: "admin" },
  { slug: "admin-platform-feedback-improvements", path: `${PATH}/improvements`, category: "admin" },
  { slug: "admin-platform-feedback-asked", path: `${PATH}/asked`, category: "admin" },
  { slug: "admin-platform-feedback-post", path: `${PATH}/pfb_blocked_1?f.kind=blocked&f.st=open`, category: "admin" },
  { slug: "admin-platform-feedback-long", path: `${PATH}/pfb_blocked_5`, category: "admin" },
  { slug: "admin-platform-feedback-shipped", path: `${PATH}/pfb_blocked_1`, category: "admin", beforeCapture: decide("Mark as shipped…") },
  { slug: "admin-platform-feedback-declined", path: `${PATH}/pfb_blocked_1`, category: "admin", beforeCapture: decide("Decline…") },
  {
    slug: "admin-platform-feedback-task",
    path: `${PATH}/pfb_blocked_1`,
    category: "admin",
    beforeCapture: async (page) => {
      await page.getByRole("button", { name: "Make a task…" }).click();
      await page.getByRole("dialog").waitFor();
    },
  },
  { slug: "admin-platform-feedback-empty", path: `${PATH}?feedback=empty`, category: "admin" },
];
