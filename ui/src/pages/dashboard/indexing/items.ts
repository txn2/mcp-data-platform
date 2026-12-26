import type { IndexFailure } from "@/api/admin/hooks/indexing";
import { sayWhen } from "@/lib/values";

// Where an indexed item is opened, by its kind (internal/admin/indexapi).

const one = (path: string) => (id: string) => `${path}/${encodeURIComponent(id)}`;

const PAGES: Record<string, (id: string) => string> = {
  resources: one("/admin/resources"),
  "portal-assets": one("/admin/assets"),
  "portal-knowledge-pages": one("/knowledge/pages"),
  "portal-collections": one("/admin/collections"),
  scripts: one("/admin/automations"),
  prompts: one("/prompts"),
  calls: one("/admin/calls"),
  tools: () => "/admin/tools",
  "catalog-datasets": () => "/admin/catalog",
  graphql_operations: one("/admin/connections/graphql"),
};

/** The page of an item. Nothing for one that is gone, or that has no page. */
export const itemPath = ({ kind, id, name }: Pick<IndexFailure, "kind" | "id" | "name">): string | undefined => (name ? PAGES[kind]?.(id) : undefined);

export const itemName = ({ name, kind_name }: Pick<IndexFailure, "name" | "kind_name">) => name || `${kind_name} that is gone`;

/** The platform looks for missing items every few minutes, and waits longer for one that keeps failing. */
export const sayNextTry = (at: string | undefined): string => (at && Date.parse(at) - Date.now() > 5 * 60_000 ? `Next try ${sayWhen(new Date(at))}.` : "Next try within 5 minutes.");
