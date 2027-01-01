import type { Page } from "@playwright/test";

import { type ScreenshotRoute } from "./route-types";

/** A phone shows one column of the board at a time. */
async function showColumn(page: Page, name: RegExp) {
  const column = page.getByRole("group", { name: "Column" }).getByRole("button", { name });
  if (await column.isVisible()) await column.click();
}

// Projects (#2892): the list with a sub-project under its parent, one project
// on each of its pages, and the sheets that start a project and add work.
export const projectRoutes: ScreenshotRoute[] = [
  { slug: "projects", path: "/portal/projects", category: "user" },
  {
    slug: "projects-new",
    path: "/portal/projects",
    category: "user",
    beforeCapture: async (page) => {
      await page.getByRole("button", { name: "New project" }).first().click();
      await page.getByRole("dialog", { name: "New project" }).waitFor();
    },
  },
  { slug: "project-overview", path: "/portal/projects/prj_web", category: "user" },
  {
    slug: "project-link",
    path: "/portal/projects/prj_web",
    category: "user",
    beforeCapture: async (page) => {
      await page.getByRole("button", { name: "Add", exact: true }).first().click();
      await page.getByRole("menuitem", { name: "Existing item…" }).click();
      await page.getByRole("dialog", { name: "Add to this project" }).waitFor();
    },
  },
  { slug: "project-knowledge", path: "/portal/projects/prj_web/knowledge/kp_web_decisions", category: "user" },
  { slug: "project-work", path: "/portal/projects/prj_web/work", category: "user" },
  { slug: "project-work-list", path: "/portal/projects/prj_web/work?view=list", category: "user" },
  { slug: "project-work-archive", path: "/portal/projects/prj_web/work?view=archive", category: "user" },
  {
    slug: "project-work-archive-card",
    path: "/portal/projects/prj_web/work",
    category: "user",
    beforeCapture: async (page) => {
      await showColumn(page, /^Backlog/);
      await page.getByRole("button", { name: "Move or open Booking form in Spanish" }).click();
      await page.getByRole("menuitem", { name: "Archive…" }).click();
      await page.getByRole("dialog", { name: "Archive “Booking form in Spanish”?" }).waitFor();
    },
  },
  {
    slug: "project-work-archive-closed",
    path: "/portal/projects/prj_web/work",
    category: "user",
    beforeCapture: async (page) => {
      await showColumn(page, /^Closed/);
      await page.getByRole("button", { name: "Archive closed items…" }).click();
      const dialog = page.getByRole("dialog", { name: "Archive closed items" });
      await dialog.getByRole("button", { name: /^Archive \d+ work items?$/ }).waitFor();
    },
  },
  { slug: "project-work-archived-item", path: "/portal/projects/prj_web/work/WEB-33", category: "user" },
  { slug: "project-work-item", path: "/portal/projects/prj_web/work/WEB-26", category: "user" },
  { slug: "project-epic", path: "/portal/projects/prj_web/work/WEB-2", category: "user" },
  { slug: "my-work", path: "/portal/work#my-work", category: "user" },
  { slug: "work-summary", path: "/portal/work#summary", category: "user" },
  { slug: "all-work", path: "/portal/work#all-work", category: "user" },
  { slug: "my-entries", path: "/portal/work#my-entries", category: "user" },
  {
    slug: "work-log",
    path: "/portal/work#my-entries",
    category: "user",
    beforeCapture: async (page) => {
      await page.getByRole("button", { name: "Add entry", exact: true }).first().click();
      await page.getByRole("dialog", { name: "Add entry" }).waitFor();
    },
  },
  { slug: "work-reports", path: "/portal/work?dates=all#reports", category: "user" },
  { slug: "project-reports", path: "/portal/projects/prj_web/reports?dates=all&columns=field%3Aactivity", category: "user" },
  {
    slug: "project-reports-entries",
    path: "/portal/projects/prj_web/reports?dates=all",
    category: "user",
    beforeCapture: async (page) => {
      await page.getByRole("table").getByRole("button").first().click();
      await page.getByRole("button", { name: "Close", exact: true }).waitFor();
    },
  },
  { slug: "project-discussions", path: "/portal/projects/prj_web/discussions", category: "user" },
  { slug: "project-chat", path: "/portal/projects/prj_web/discussions/chat", category: "user", waitFor: "text=Which door do they use?" },
  { slug: "project-topic", path: "/portal/projects/prj_web/discussions/tpc-closed-location", category: "user" },
  { slug: "project-timeline", path: "/portal/projects/prj_web/timeline", category: "user" },
  { slug: "project-knowledge-list", path: "/portal/projects/prj_web/knowledge", category: "user" },
  { slug: "project-resources", path: "/portal/projects/prj_web/resources", category: "user" },
  { slug: "project-team", path: "/portal/projects/prj_web/team", category: "user" },
  { slug: "project-details", path: "/portal/projects/prj_web/details", category: "user" },
  { slug: "projects-filtered", path: "/portal/projects?f.a%3Aclient-project.service-level=standard", category: "user" },
  { slug: "attribute-work", path: "/portal/attributes/client-project/billing-code/ACME-2041", category: "user" },
];
