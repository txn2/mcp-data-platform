import type { ScreenshotRoute } from "./route-types";

// Storage (#3448): what is getting full, what takes the room, and the files
// that the portal does not know. Apart from route-manifest.ts for its size.
const PATH = "/portal/admin/storage";

export const storageRoutes: ScreenshotRoute[] = [
  { slug: "admin-storage", path: PATH, category: "admin" },
  {
    slug: "admin-storage-history",
    path: PATH,
    category: "admin",
    beforeCapture: async (page) => {
      await page.getByRole("button", { name: "History of Bucket acme-portal-assets" }).click();
      await page.getByRole("heading", { name: "How it grew" }).waitFor();
    },
  },
  {
    slug: "admin-storage-files",
    path: PATH,
    category: "admin",
    beforeCapture: async (page) => {
      await page.getByRole("button", { name: "2: Entries without their file, show them" }).click();
      await page.getByRole("dialog").waitFor();
    },
  },
];
