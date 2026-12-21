import { type ScreenshotRoute } from "./route-types";

/** Admin > Secrets. */
export const adminSecretRoutes: ScreenshotRoute[] = [
  {
    // Stored secrets (#2051): the list, one secret's editor, and the form a
    // secret is created with. No value is ever shown.
    slug: "admin-secrets",
    path: "/portal/admin/secrets",
    category: "admin",
  },
  {
    slug: "admin-secret-edit",
    path: "/portal/admin/secrets/portal_password",
    category: "admin",
  },
  {
    slug: "admin-secret-new",
    path: "/portal/admin/secrets/new",
    category: "admin",
  },
  {
    // A secret with no value yet (#3199), which a connection waits for
    // (admin-connection-waiting).
    slug: "admin-secret-waiting",
    path: "/portal/admin/secrets/acme-shipping-key",
    category: "admin",
  },
];
