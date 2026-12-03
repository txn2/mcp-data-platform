import type { ScreenshotRoute } from "./route-types";

// Home (#2504), saved views (#2505) and the tidying views beside Assets and
// Collections (#2509).
export const libraryRoutes: ScreenshotRoute[] = [
  {
    // Home: recent work, favorites, drafts and what is waiting.
    slug: "home",
    path: "/portal/",
    category: "user",
  },
  {
    slug: "assets-unused",
    path: "/portal/unused",
    category: "user",
  },
  {
    slug: "assets-duplicates",
    path: "/portal/duplicates",
    category: "user",
  },
  {
    // Saved views (#2505): the Views tab, and one view on a board by status.
    slug: "assets-views",
    path: "/portal/views",
    category: "user",
  },
  {
    slug: "assets-view-board",
    path: "/portal/views/view-001",
    category: "user",
  },
  {
    slug: "assets-trash",
    path: "/portal/trash",
    category: "user",
  },
];
