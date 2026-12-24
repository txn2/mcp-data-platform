import { type ScreenshotRoute } from "./route-types";

// Projects (#2892): the list with a sub-project under its parent, one project
// on each of its tabs, and the dialogs that start a project and link work.
// The mock caller leads every project.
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
      await page.getByRole("button", { name: "Link existing" }).click();
      await page.getByRole("dialog", { name: "Add to Northwind website" }).waitFor();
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
      await page.getByRole("region", { name: /^Backlog,/ }).getByRole("button", { name: "Actions for WEB-21" }).click();
      await page.getByRole("menuitem", { name: "Archive…" }).click();
      await page.getByRole("dialog", { name: "Archive WEB-21" }).waitFor();
    },
  },
  {
    slug: "project-work-archive-closed",
    path: "/portal/projects/prj_web/work",
    category: "user",
    beforeCapture: async (page) => {
      await page.getByRole("region", { name: /^Closed,/ }).getByRole("button", { name: "Archive closed before…" }).click();
      const dialog = page.getByRole("dialog", { name: "Archive closed work items" });
      await dialog.getByLabel("Closed before").fill("2027-01-01");
      await dialog.getByText("2 work items closed before this date.").waitFor();
    },
  },
  { slug: "project-work-archived-item", path: "/portal/projects/prj_web/work/WEB-31", category: "user" },
  { slug: "project-work-item", path: "/portal/projects/prj_web/work/WEB-26", category: "user" },
  { slug: "my-work", path: "/portal/my-work", category: "user" },
  { slug: "project-timeline", path: "/portal/projects/prj_web/timeline", category: "user" },
  { slug: "project-knowledge-list", path: "/portal/projects/prj_web/knowledge", category: "user" },
  { slug: "project-resources", path: "/portal/projects/prj_web/resources", category: "user" },
  { slug: "project-team", path: "/portal/projects/prj_web/team", category: "user" },
  { slug: "project-details", path: "/portal/projects/prj_web/details", category: "user" },
  { slug: "projects-filtered", path: "/portal/projects?attr=client-project.service-level:is:standard%7Cretainer", category: "user" },
  { slug: "attribute-work", path: "/portal/attributes/client-project/billing-code/ACME-2041", category: "user" },
  { slug: "admin-settings-attributes", path: "/portal/admin/settings/attributes", category: "admin" },
];
