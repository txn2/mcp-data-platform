import { assetViewerRoutes } from "./route-assets";
import { channelRoutes } from "./route-channels";
import { storageRoutes } from "./route-storage";
import { bulkRoutes } from "./route-bulk";
import { libraryRoutes } from "./route-library";
import { accessSettingsRoutes } from "./route-access";
import { adminResourceRoutes, userResourceRoutes } from "./route-resources";
import { drawerRoutes } from "./route-drawers";
import { scratchTableRoutes } from "./route-scratch-tables";
import { apiBrowserAdminRoutes, apiBrowserUserRoutes } from "./route-apis";
import { sectionIntroRoutes } from "./route-section-intros";
import { assetFeedbackRoutes } from "./route-feedback-sheet";
import { adminCatalogRoutes, knowledgeCatalogRoutes } from "./route-catalog";
import { adminWebhookRoutes } from "./route-webhooks";
import { platformFeedbackRoutes } from "./route-platform-feedback";
import { adminConnectionRoutes } from "./route-connections";
import { adminPersonaRoutes } from "./route-personas";
import { adminScriptRoutes, workRoutes } from "./route-scripts";
import {
  openCollectionDetailsDialog,
  openKnowledgeGraph,
  openKnowledgeGraphCorpus,
  openPersonaScopeTab,
  openShareDialog,
  openShareDialogPublicLink,
  openShareDialogWithRecipient,
  openShareDialogAccessMenu,
  openShareDialogSearching,
} from "./route-actions";
import {
  runToolTryIt,
  waitForCollectionThumbnails,
} from "./route-actions-tools";
import { type ScreenshotRoute } from "./route-types";

export type { ScreenshotRoute };

export const routes: ScreenshotRoute[] = [
  // =========================================================================
  // User Portal Routes
  // =========================================================================

  {
    slug: "activity",
    path: "/portal/activity",
    category: "user",
  },
  {
    // The reader's own sessions, the second face of the Activity section.
    slug: "my-sessions",
    path: "/portal/activity/sessions",
    category: "user",
  },
  {
    // The reader's own recorded calls, the third face of the Activity
    // section: what they ran, why, and what came of it.
    slug: "my-calls",
    path: "/portal/activity/calls",
    category: "user",
  },
  {
    slug: "my-assets",
    path: "/portal/assets",
    category: "user",
  },
  ...libraryRoutes,
  {
    // Assets page in the Shared ownership scope (replaces the removed
    // standalone Shared With Me page, consolidated in #616). The clicked
    // scope persists in localStorage (shared with Collections), so clear it
    // after clicking to keep later captures order-independent.
    slug: "assets-shared",
    path: "/portal/assets",
    category: "user",
    beforeCapture: async (page) => {
      // Unconditional click: this capture's whole identity is the Shared
      // scope, so a missing tab must fail the run, not silently publish an
      // All-scope screenshot under the assets-shared name.
      await page.getByRole("tab", { name: "Shared" }).click();
      await page.waitForTimeout(500);
      await page.evaluate(() => localStorage.removeItem("asset-scope"));
    },
  },
  {
    slug: "collections",
    path: "/portal/collections",
    category: "user",
    beforeCapture: waitForCollectionThumbnails,
  },
  ...apiBrowserUserRoutes,
  {
    slug: "collection-view",
    path: "/portal/collections/col-001",
    category: "user",
  },
  {
    // Collection editor (drag-and-drop section/asset authoring). Rendering
    // only needs the GET (sections + resolved items), which the mock provides.
    slug: "collection-edit",
    path: "/portal/collections/col-001/edit",
    category: "user",
  },
  ...userResourceRoutes,
  ...scratchTableRoutes,
  {
    // Standalone feedback channel.
    slug: "feedback",
    path: "/portal/feedback",
    category: "user",
  },
  {
    // Per-asset feedback drawer, opened over the asset viewer.
    slug: "asset-feedback",
    path: "/portal/assets/ast-001",
    category: "user",
    beforeCapture: async (page) => {
      // Scope to main so the toolbar button wins over the sidebar nav entry.
      const btn = page
        .getByRole("main")
        .getByRole("button", { name: /Feedback/ })
        .first();
      if (await btn.isVisible()) {
        await btn.click();
        await page.waitForTimeout(500);
      }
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
      await page
        .getByRole("main")
        .getByRole("button", { name: /Feedback/ })
        .first()
        .click();
      await page
        .getByRole("button", { name: /We don't use that term/ })
        .click();
      await page.waitForTimeout(500);
    },
  },
  // An asset's feedback: the mention composer (#627) and the phone sheet (#2705).
  ...assetFeedbackRoutes,
  {
    // KnowledgeHub (#661): one /knowledge route, three hash-driven tabs plus
    // the review queue, which is addressable on its own so the review-queue
    // alert email can link straight to it (#803). The tabs expand to
    // knowledge-{knowledge,insights,memory,review} captures, so no standalone
    // #insights / #memory entries (they would collide).
    slug: "knowledge",
    path: "/portal/knowledge",
    category: "user",
    tabs: ["knowledge", "insights", "memory", "review"],
    beforeCapture: async (page) => {
      // On the "Search All" sub-tab (knowledge tab default) type a query so the
      // capture shows grouped federated results with a coverage summary instead
      // of an empty prompt. The search box is absent on the insights/memory
      // tabs, so this no-ops there.
      const search = page.getByPlaceholder(/Search all knowledge/i);
      if (await search.isVisible().catch(() => false)) {
        await search.fill("revenue");
        await page.waitForTimeout(900);
      }
    },
  },
  // The Catalog section (#1194, #1921): the one route holding every catalog
  // surface, captured for its inner tab row and the table list.
  {
    slug: "knowledge-catalog",
    path: "/portal/knowledge/catalog",
    category: "user",
  },
  ...knowledgeCatalogRoutes,
  {
    // The knowledge corpus drawn as a graph (#1162): the alternate layout to the
    // card list, showing which pages cluster around an entity and which stand alone.
    slug: "knowledge-graph",
    path: "/portal/knowledge/pages",
    category: "user",
    beforeCapture: openKnowledgeGraph,
  },
  {
    // The same graph in its whole-corpus overview, where the detected clusters
    // are drawn as regions rather than reported one node at a time.
    slug: "knowledge-graph-corpus",
    path: "/portal/knowledge/pages",
    category: "user",
    beforeCapture: openKnowledgeGraphCorpus,
  },
  {
    slug: "prompts",
    path: "/portal/prompts",
    category: "user",
  },
  ...workRoutes,
  {
    // Personal prompt create form.
    slug: "prompt-create",
    path: "/portal/prompts",
    category: "user",
    beforeCapture: async (page) => {
      const btn = page.locator("button:has-text('New Prompt')").first();
      if (await btn.isVisible()) {
        await btn.click();
        await page.waitForTimeout(600);
      }
    },
  },
  {
    // Library bucket: approved shared prompts grouped by collection (#1010).
    slug: "prompts-library",
    path: "/portal/prompts",
    category: "user",
    beforeCapture: async (page) => {
      const tab = page.getByRole("tab", { name: /^Library/ }).first();
      if (await tab.isVisible()) {
        await tab.click();
        await page.waitForTimeout(600);
      }
    },
  },
  {
    // Collections manager dialog (create/rename/delete groups) (#1010).
    slug: "prompt-collections",
    path: "/portal/prompts",
    category: "user",
    beforeCapture: async (page) => {
      const btn = page.locator("button:has-text('Collections')").first();
      if (await btn.isVisible()) {
        await btn.click();
        await page.waitForTimeout(600);
      }
    },
  },
  {
    // User-facing prompt viewer (/prompts/:id). prompt-010 is a personal prompt.
    slug: "prompt-view",
    path: "/portal/prompts/prompt-010",
    category: "user",
  },
  {
    // Library prompt viewer with version history, approval provenance, and a
    // pending draft awaiting review (#1010).
    slug: "prompt-view-library",
    path: "/portal/prompts/prompt-003",
    category: "user",
  },
  {
    // Version diff between an older snapshot and the served version (#1010).
    slug: "prompt-version-diff",
    path: "/portal/prompts/prompt-003",
    category: "user",
    beforeCapture: async (page) => {
      const btn = page.locator("button:has-text('Diff vs current')").last();
      if (await btn.isVisible()) {
        await btn.click();
        await page.waitForTimeout(600);
      }
    },
  },
  {
    // The Share dialog as it opens (#2291): the box, who has access, General
    // access, the posts, and the footer.
    slug: "asset-share",
    path: "/portal/assets/ast-001",
    category: "user",
    beforeCapture: openShareDialog,
  },
  {
    // Two letters typed: the matching groups and people (#2291).
    slug: "asset-share-search",
    path: "/portal/assets/ast-001",
    category: "user",
    beforeCapture: openShareDialogSearching,
  },
  {
    // General access's menu, the three modes side by side (#2291).
    slug: "asset-share-access-menu",
    path: "/portal/assets/ast-001",
    category: "user",
    beforeCapture: openShareDialogAccessMenu,
  },
  {
    // An asset anyone with the link can open (#1279, #2291): the warning
    // tint, the date it stops working and Copy link promoted.
    slug: "asset-share-public",
    path: "/portal/assets/ast-001",
    category: "user",
    beforeCapture: openShareDialogPublicLink,
  },
  {
    // Adding people: a person and a guest, the guest note, Send an email and
    // the message (#1016, #2291).
    slug: "asset-share-recipient",
    path: "/portal/assets/ast-001",
    category: "user",
    beforeCapture: openShareDialogWithRecipient,
  },

  ...assetViewerRoutes,
  ...channelRoutes,
  {
    // Per-user settings: email notification preferences (#631).
    slug: "settings",
    path: "/portal/settings",
    category: "user",
  },
  {
    // Who the portal is signed in as (#2215), opened from the sidebar footer.
    slug: "profile",
    path: "/portal/profile",
    category: "user",
  },

  // =========================================================================
  // Admin Routes
  // =========================================================================

  {
    slug: "admin-dashboard",
    path: "/portal/admin",
    category: "admin",
  },
  {
    slug: "admin-assets",
    path: "/portal/admin/assets",
    category: "admin",
  },
  {
    slug: "admin-asset-detail",
    path: "/portal/admin/assets/ast-007",
    category: "admin",
  },
  {
    slug: "admin-collections",
    path: "/portal/admin/collections",
    category: "admin",
  },
  {
    // The agent-owned collection: the case the admin surface exists for, since
    // no owner-scoped list can show it (#1292).
    slug: "admin-collection-detail",
    path: "/portal/admin/collections/col-agent-001",
    category: "admin",
  },
  {
    // The form behind Edit details: the two fields an admin may correct on a
    // collection they do not own.
    slug: "admin-collection-edit",
    path: "/portal/admin/collections/col-agent-001",
    category: "admin",
    beforeCapture: openCollectionDetailsDialog,
  },
  // ToolsPage is a master-detail view that keeps selection + active tab in URL
  // *search params* (?selected=&tab=), not the hash. So each detail tab is its
  // own route with the full query string baked into `path` (no `tabs` field).
  // The detail tabs (overview/tryit/activity/visibility) render for any tool;
  // enrichment only renders for gateway-proxied (mcp) tools, so it points at a
  // gateway tool with cross-enrichment rules.
  {
    slug: "admin-tools-overview",
    path: "/portal/admin/tools?selected=trino_query",
    category: "admin",
  },
  {
    slug: "admin-tools-tryit",
    path: "/portal/admin/tools?selected=trino_query&tab=tryit",
    category: "admin",
    beforeCapture: runToolTryIt,
  },
  {
    slug: "admin-tools-activity",
    path: "/portal/admin/tools?selected=trino_query&tab=activity",
    category: "admin",
  },
  {
    slug: "admin-tools-visibility",
    path: "/portal/admin/tools?selected=trino_query&tab=visibility",
    category: "admin",
  },
  {
    slug: "admin-tools-enrichment",
    path: "/portal/admin/tools?selected=crm_search_accounts&tab=enrichment",
    category: "admin",
  },
  {
    // AuditLogPage's real hash tabs are
    // mcp/apigateway/health/indexing/events/delivery (there is no
    // "overview" tab; the default is "mcp"). The "indexing" tab is where
    // IndexingPage renders and "delivery" is Delivery history (#2909).
    // Capturing all six keeps this in sync with the merged Dashboard activity
    // view.
    slug: "admin-audit",
    path: "/portal/admin/audit",
    category: "admin",
    tabs: [
      "mcp",
      "apigateway",
      "health",
      "indexing",
      "events",
      "delivery",
    ],
  },
  {
    slug: "admin-sessions",
    path: "/portal/admin/sessions",
    category: "admin",
  },
  {
    // The operator's catalog of every recorded call, with the outcome each
    // was derived to and the reuse that argues for publishing it.
    slug: "admin-calls",
    path: "/portal/admin/calls",
    category: "admin",
  },
  {
    slug: "admin-api-catalogs",
    path: "/portal/admin/api-catalogs",
    category: "admin",
  },
  ...apiBrowserAdminRoutes,
  {
    // The platform's own REST surface, rendered from the document it serves
    // (#1742). ReDoc fetches that document and converts it before it paints
    // anything, so the capture waits for a tag section rather than for the
    // page: the shell is ready long before the reference is.
    slug: "admin-api-reference",
    path: "/portal/admin/api-reference",
    category: "admin",
    waitFor: "h2:has-text('Gateway')",
  },
  // Config editors (CodeMirror MarkdownEditor). These were excluded over a
  // duplicate-@codemirror/state crash in headless mode, now fixed via
  // resolve.dedupe in vite.config.ts.
  {
    slug: "admin-description",
    path: "/portal/admin/description",
    category: "admin",
  },
  {
    slug: "admin-agent-instructions",
    path: "/portal/admin/agent-instructions",
    category: "admin",
  },
  ...adminConnectionRoutes,
  ...adminPersonaRoutes,
  ...adminResourceRoutes,
  {
    slug: "admin-prompts",
    path: "/portal/admin/prompts",
    category: "admin",
  },
  {
    slug: "admin-resources",
    path: "/portal/admin/resources",
    category: "admin",
    beforeCapture: openPersonaScopeTab,
  },
  {
    slug: "admin-keys",
    path: "/portal/admin/keys",
    category: "admin",
  },
  // Users, and one person (#2269): personas, addresses and No access.
  { slug: "admin-users", path: "/portal/admin/users", category: "admin" },
  { slug: "admin-user", path: "/portal/admin/users/sarah.chen%40example.com", category: "admin" },
  // The programs that sign people in (#2958).
  { slug: "admin-oauth-clients", path: "/portal/admin/oauth-clients", category: "admin" },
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
  ...adminWebhookRoutes,
  ...adminCatalogRoutes,
  {
    slug: "admin-changelog",
    path: "/portal/admin/changelog",
    category: "admin",
  },
  {
    // Platform settings (#2093): the section nav, open on its first section,
    // Email, the SMTP configuration for email notifications (#631).
    slug: "admin-settings",
    path: "/portal/admin/settings",
    category: "admin",
  },
  {
    // The connection-revocation alert and its escalation (#1694), on its own
    // section route.
    slug: "admin-settings-connection-alert",
    path: "/portal/admin/settings/connection-revocations",
    category: "admin",
  },
  ...storageRoutes,
  ...bulkRoutes,
  {
    // The maps section (#2068): the mock carries a region in each state a
    // fetch moves through (fetching with progress, ready, failed while the
    // previous build serves, queued).
    slug: "admin-settings-maps",
    path: "/portal/admin/settings/maps",
    category: "admin",
  },
  { slug: "admin-settings-file-scanner", path: "/portal/admin/settings/file-scanner", category: "admin" }, // #3032
  { slug: "admin-settings-embed-hosts", path: "/portal/admin/settings/embed-hosts", category: "admin" }, // #2069
  ...platformFeedbackRoutes,
  {
    // The named bot checks a bot_check endpoint picks from (#2173, #2259):
    // each check's provider, the endpoints using it, and the proof of work's
    // difficulty and how a flood raises it.
    slug: "admin-settings-bot-checks",
    path: "/portal/admin/settings/bot-checks",
    category: "admin",
  },
  ...accessSettingsRoutes,
  ...adminScriptRoutes,

  // =========================================================================
  // Editor / create forms — the rich authoring states behind the list views.
  // =========================================================================
  {
    slug: "admin-catalog-create",
    path: "/portal/admin/api-catalogs",
    category: "admin",
    beforeCapture: async (page) => {
      const btn = page.locator("button:has-text('New catalog')").first();
      if (await btn.isVisible()) {
        await btn.click();
        await page.waitForTimeout(600);
      }
    },
  },
  {
    slug: "admin-key-create",
    path: "/portal/admin/keys",
    category: "admin",
    beforeCapture: async (page) => {
      const btn = page.locator("button:has-text('Add Key')").first();
      if (await btn.isVisible()) {
        await btn.click();
        await page.waitForTimeout(600);
      }
    },
  },
  {
    slug: "admin-prompt-create",
    path: "/portal/admin/prompts",
    category: "admin",
    beforeCapture: async (page) => {
      const btn = page.locator("button:has-text('New Prompt')").first();
      if (await btn.isVisible()) {
        await btn.click();
        await page.waitForTimeout(600);
      }
    },
  },

  ...drawerRoutes,

  // =========================================================================
  // Section intros (#1570): every reader-facing section's intro, collapsed.
  // Last in the manifest, and each one restores the expanded default, so
  // nothing earlier in the run is captured in a state these left behind.
  // =========================================================================
  ...sectionIntroRoutes,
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
