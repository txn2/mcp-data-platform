import type { Page } from "@playwright/test";

import { from, fromMenu, pressing } from "./helpers/opens";
import { type ScreenshotRoute } from "./route-types";

// Connections (#3461 to #3478): the list, a connection with each of its parts,
// the editor of each kind with the ways to sign in, and the windows over them.

const LIST = "/portal/admin/connections";

type Before = (page: Page) => Promise<void>;
const at = (slug: string, path: string, ...steps: Before[]): ScreenshotRoute => ({
  slug, path: LIST + path, category: "admin",
  ...(steps.length > 0 && { beforeCapture: async (page) => { for (const step of steps) await step(page); } }),
});

export const adminConnectionRoutes: ScreenshotRoute[] = [
  at("admin-connections", ""),
  at("admin-connections-attention", "?f.attention=yes"),
  at("admin-connection", "/api/shop"),
  at("admin-connection-waiting", "/api/acme-shipping"),
  at("admin-connection-sign-in", "/api/shop/sign-in"),
  at("admin-connection-operations", "/api/shop/operations"),
  at("admin-connection-mcp-tools", "/mcp/calendar/tools"),
  at("admin-connection-settings", "/api/shop/settings"),
  at("admin-connection-oauth-shadowed", "/api/acme-analytics-api/settings"),
  at("admin-connection-delete", "/s3/reports", fromMenu(/^More for/, /^Delete/)),
  // Handlers, and trying a call on them.
  at("admin-connection-handlers", "/api/shop/handlers"),
  at("admin-connection-handler-new", "/api/shop/handlers", fromMenu("Add handler…", /^policy/i)),
  at("admin-connection-handler-approve", "/api/shop/handlers", pressing("Approve version 4…")),
  at("admin-connection-test", "/api/shop/test"),
  // GraphQL: a schema that is held while the API does not give it, and none.
  at("admin-connection-graphql-schema", "/graphql/supplier-4/schema"),
  at("admin-connection-graphql-no-schema", "/graphql/suppliers/schema"),
  at("admin-connection-graphql-upload", "/graphql/suppliers/schema", pressing("Upload a schema…")),
  // The rules that add data to the answers of an MCP server.
  at("admin-connection-enrichment", "/mcp/calendar/enrichment"),
  at("admin-connection-rule-new", "/mcp/calendar/enrichment", pressing("Add a rule")),
  // The editor: what to connect, and each kind.
  at("admin-connection-create", "/new"),
  ...["trino", "s3", "api", "graphql", "mcp", "appdb"].map((kind) => at(`admin-connection-new-${kind}`, `/new?kind=${kind}`)),
  at("admin-connection-edit", "/trino/warehouse/edit"),
  at("admin-connection-oauth", "/api/acme-billing-api/edit", from("Signs in with")),
  at("admin-connection-token-lifetime", "/api/acme-billing-api/edit", pressing("More settings"), from("Rights to ask for")),
  at("admin-connection-signed-jwt", "/api/acme-erp-api/edit", from("Signs in with")),
  at("admin-connection-jwt-bearer", "/api/acme-ledger-api/edit", from("Signs in with")),
];
