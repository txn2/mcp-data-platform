import type { Page } from "@playwright/test";

import { fromMenu, pressing } from "./helpers/opens";
import { type ScreenshotRoute } from "./route-types";

// Webhooks (#3490 to #3497): the four parts of the list, a source of each
// kind, their windows, and the editor of each kind.

const LIST = "/portal/admin/webhooks";
const at = (slug: string, path: string, beforeCapture?: (page: Page) => Promise<void>): ScreenshotRoute => ({ slug, path: LIST + path, category: "admin", beforeCapture });
const MORE = /^More actions$/;

export const adminWebhookRoutes: ScreenshotRoute[] = [
  at("admin-webhooks", ""),
  at("admin-webhooks-requests", "?tab=requests"),
  at("admin-webhooks-refused", "?tab=refused"),
  at("admin-webhooks-servers", "?tab=servers"),
  // A source of each kind.
  at("admin-webhook-detail", "/email-events"),
  at("admin-webhook-mailbox", "/invoice-inbox"),
  at("admin-webhook-database", "/store-database-orders"),
  at("admin-webhook-form", "/form-store-visit"),
  at("admin-webhook-silence", "/email-events", fromMenu(MORE, /^Inactivity alert/)),
  at("admin-webhook-turn-off", "/email-events", fromMenu(MORE, /^Turn off/)),
  at("admin-webhook-find-missing", "/supplier-prices", fromMenu(MORE, /^Restore missing events/)),
  at("admin-webhook-delete", "/new-orders", fromMenu(MORE, /^Delete/)),
  at("admin-webhook-mailbox-reread", "/invoice-inbox", pressing("Import from a folder again")),
  // The editor.
  at("admin-webhook-new", "/new"),
  ...(["http", "imap", "postgres"] as const).map((kind) => at(`admin-webhook-new-${kind}`, `/new?kind=${kind}`)),
  at("admin-webhook-edit", "/email-events/edit"),
  at("admin-webhook-mailbox-edit", "/invoice-inbox/edit"),
];
