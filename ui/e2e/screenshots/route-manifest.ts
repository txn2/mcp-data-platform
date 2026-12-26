import { assetViewerRoutes } from "./route-assets";
import { changeLogRoutes } from "./route-change-log";
import { channelRoutes } from "./route-channels";
import { storageRoutes } from "./route-storage";
import { homeRoutes } from "./route-home";
import { adminLibraryRoutes, libraryRoutes } from "./route-library";
import { ownRoutes } from "./route-own";
import { settingsRoutes } from "./route-settings";
import { adminResourceRoutes, userResourceRoutes } from "./route-resources";
import { scratchTableRoutes } from "./route-scratch-tables";
import { apiBrowserAdminRoutes, apiBrowserUserRoutes } from "./route-apis";
import { assetFeedbackRoutes } from "./route-feedback-sheet";
import { adminKnowledgeRoutes, knowledgeRoutes } from "./route-knowledge";
import { accessRoutes } from "./route-people";
import { adminWebhookRoutes } from "./route-webhooks";
import { promptAdminRoutes, promptUserRoutes } from "./route-prompts";
import { platformFeedbackRoutes } from "./route-platform-feedback";
import { adminConnectionRoutes } from "./route-connections";
import { adminScriptRoutes, workRoutes } from "./route-scripts";
import { dashboardRoutes, platformTextRoutes, toolRoutes } from "./route-operations";
import { openFeedback } from "./route-actions";
import { type ScreenshotRoute } from "./route-types";

export type { ScreenshotRoute };

export const routes: ScreenshotRoute[] = [
  // =========================================================================
  // User Portal Routes
  // =========================================================================

  ...homeRoutes,
  ...libraryRoutes,
  ...apiBrowserUserRoutes,
  ...userResourceRoutes,
  ...scratchTableRoutes,
  {
    // Per-asset feedback drawer, opened over the asset viewer.
    slug: "asset-feedback",
    path: "/portal/assets/ast-001",
    category: "user",
    beforeCapture: async (page) => {
      await openFeedback(page);
      await page.waitForTimeout(500);
    },
  },
  {
    // Feedback thread detail (timeline + reply + moderation).
    slug: "asset-feedback-detail",
    path: "/portal/assets/ast-001",
    category: "user",
    beforeCapture: async (page) => {
      // Both clicks auto-wait. An `isVisible()` guard does not retry, so with
      // the panel or its thread list a frame late the step was skipped without
      // error and the detail slug captured the list — or the bare viewer.
      await openFeedback(page);
      await page
        .getByRole("button", { name: /We don't use that term/ })
        .click();
      await page.waitForTimeout(500);
    },
  },
  // An asset's feedback: the mention composer (#627) and the phone sheet (#2705).
  ...assetFeedbackRoutes,
  ...knowledgeRoutes,
  ...promptUserRoutes,
  ...assetViewerRoutes,
  ...channelRoutes,
  ...workRoutes,
  {
    // Everything that matches some words, with the kinds beside it (#3291).
    slug: "search",
    path: "/portal/search?q=revenue",
    category: "user",
  },
  ...ownRoutes,

  // =========================================================================
  // Admin Routes
  // =========================================================================

  ...dashboardRoutes,
  ...adminLibraryRoutes,
  ...toolRoutes,
  ...apiBrowserAdminRoutes,
  ...platformTextRoutes,
  ...adminConnectionRoutes,
  ...adminResourceRoutes,
  ...promptAdminRoutes,
  ...accessRoutes,
  ...adminWebhookRoutes,
  ...adminKnowledgeRoutes,
  ...changeLogRoutes,
  ...storageRoutes,
  ...platformFeedbackRoutes,
  ...settingsRoutes,
  ...adminScriptRoutes,

  // =========================================================================
  // Editor / create forms — the rich authoring states behind the list views.
  // =========================================================================


  // =========================================================================
  // Section intros (#1570): every reader-facing section's intro, collapsed.
  // Last in the manifest, and each one restores the expanded default, so
  // nothing earlier in the run is captured in a state these left behind.
  // =========================================================================
];

/**
 * Routes intentionally NOT captured in screenshot runs. Documented
 * here so the route-sync test can distinguish "missing manifest entry
 * (bug)" from "deliberately excluded (known infra constraint)."
 *
 * Each entry MUST include the AppShell pageTitles key (without the
 * /portal prefix) and a reason. When re-enabling a route, remove its
 * key from this set AND add a normal entry to `routes` above.
 */
export const excludedRoutes: ReadonlySet<string> = new Set([
  // No routes are currently excluded. Add a pageTitles key here (with a
  // documented reason) only when a route genuinely cannot be captured.
]);
