import type { ScreenshotRoute } from "./route-types";

// Settings sections kept apart from route-manifest.ts for its size: requests
// for access (#2090), General feedback (#2603), refused addresses (#3181), and
// those that need nothing opened first (#3268).
export const accessSettingsRoutes: ScreenshotRoute[] = [
  {
    // Whether the request page names the item, and how long a request for
    // access waits.
    slug: "admin-settings-access-requests",
    path: "/portal/admin/settings/access-requests",
    category: "admin",
  },
  {
    // Who is told of a General feedback post: the people it reaches, the
    // personas with their counts, recipients, channels, the acknowledgement.
    slug: "admin-settings-general-feedback",
    path: "/portal/admin/settings/general-feedback",
    category: "admin",
  },
  {
    // The address ranges no fetch reaches, from the configuration file.
    slug: "admin-settings-refused-addresses",
    path: "/portal/admin/settings/refused-addresses",
    category: "admin",
  },
  { slug: "admin-settings-api-changes", path: "/portal/admin/settings/api-changes", category: "admin" },
  { slug: "admin-settings-application-databases", path: "/portal/admin/settings/application-databases", category: "admin" },
  { slug: "admin-settings-approvals-queue", path: "/portal/admin/settings/approvals-queue", category: "admin" },
  { slug: "admin-settings-knowledge-review", path: "/portal/admin/settings/knowledge-review", category: "admin" },
  { slug: "admin-settings-resources", path: "/portal/admin/settings/resources", category: "admin" },
  { slug: "admin-settings-integrations", path: "/portal/admin/settings/integrations", category: "admin" },
  { slug: "admin-settings-references", path: "/portal/admin/settings/references", category: "admin" },
  { slug: "admin-settings-personas", path: "/portal/admin/settings/personas", category: "admin" },
  { slug: "admin-settings-draft-limits", path: "/portal/admin/settings/draft-limits", category: "admin" },
];
