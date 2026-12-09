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
      await page.getByRole("dialog", { name: "Link existing" }).waitFor();
    },
  },
  { slug: "project-knowledge", path: "/portal/projects/prj_web/knowledge/kp_web_decisions", category: "user" },
  { slug: "project-resources", path: "/portal/projects/prj_web/resources", category: "user" },
  { slug: "project-team", path: "/portal/projects/prj_web/team", category: "user" },
  { slug: "project-details", path: "/portal/projects/prj_web/details", category: "user" },
  { slug: "admin-settings-projects", path: "/portal/admin/settings/projects", category: "admin" },
];
