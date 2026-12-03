import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiFetch } from "../client";

// A catalog's vendor knowledge (#2880): the archive of pages and automations
// its vendor publishes, imported while a connection of the catalog is
// trusted. The shapes mirror internal/admin/apiknowledgeapi and
// internal/apiknowledge.

export type KnowledgeItemChange = "added" | "changed" | "removed";

/** KnowledgeChangeItem is one page or automation an update adds, changes or removes. */
export interface KnowledgeChangeItem {
  name: string;
  /** An automation's kind; absent for a page. */
  kind?: "template" | "library";
  change: KnowledgeItemChange;
  version?: number;
  from?: number;
  /** A page's body before and after, for the diff a held update shows. */
  before?: string;
  after?: string;
}

export interface KnowledgeFinding {
  kind: "page" | "automation";
  name: string;
  reason: string;
}

export interface KnowledgeReport {
  pages: KnowledgeChangeItem[];
  automations: KnowledgeChangeItem[];
  held: KnowledgeFinding[];
  skipped: KnowledgeFinding[];
  first?: boolean;
}

export interface KnowledgeChange {
  id: string;
  catalog: string;
  status: "applied" | "pending" | "discarded";
  trigger: "schedule" | "manual";
  report: KnowledgeReport;
  created_by: string;
  created_at: string;
  decided_by?: string;
  decided_at?: string;
}

export interface KnowledgePageView {
  slug: string;
  title: string;
  version: number;
  status: "serving" | "held" | "skipped";
  reason?: string;
  hidden: boolean;
}

export interface KnowledgeAutomationView {
  name: string;
  kind: "template" | "library";
  version?: number;
  status: "serving" | "held" | "skipped";
  reason?: string;
  /** How many automations load each version of a library, by version. */
  loaders?: Record<string, number>;
}

export interface CatalogKnowledge {
  catalog: string;
  configured: boolean;
  /** The knowledge URL with each query value masked. */
  url: string;
  hold: boolean;
  refresh_interval_seconds: number;
  vendor: string;
  entry: string;
  last_checked_at?: string;
  last_result: "" | "unchanged" | "applied" | "held" | "failed" | "untrusted";
  last_error?: string;
  last_applied_at?: string;
  updated_by?: string;
  connections: { name: string; trusted: boolean }[];
  trusted: boolean;
  pages: KnowledgePageView[];
  automations: KnowledgeAutomationView[];
  pending?: KnowledgeChange;
  history: KnowledgeChange[];
}

/** CatalogKnowledgeInput saves the settings. url omitted keeps the stored one. */
export interface CatalogKnowledgeInput {
  url?: string;
  hold: boolean;
  refresh_interval_seconds: number;
}

export interface KnowledgeCheckResult {
  result: CatalogKnowledge["last_result"];
  error?: string;
  report?: KnowledgeReport;
}

const path = (catalogID: string) => `/api-catalogs/${encodeURIComponent(catalogID)}/knowledge`;
const key = (catalogID: string) => ["api-catalogs", catalogID, "knowledge"] as const;

export function useCatalogKnowledge(catalogID: string) {
  return useQuery({
    queryKey: key(catalogID),
    queryFn: () => apiFetch<CatalogKnowledge>(path(catalogID)),
    enabled: !!catalogID,
  });
}

function useKnowledgeMutation<TIn, TOut>(fn: (catalogID: string, input: TIn) => Promise<TOut>) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ catalogID, input }: { catalogID: string; input: TIn }) => fn(catalogID, input),
    onSettled: (_d, _e, { catalogID }) => qc.invalidateQueries({ queryKey: key(catalogID) }),
  });
}

export function useSaveCatalogKnowledge() {
  return useKnowledgeMutation((catalogID, input: CatalogKnowledgeInput) =>
    apiFetch<CatalogKnowledge>(path(catalogID), { method: "PUT", body: JSON.stringify(input) }),
  );
}

export function useRemoveCatalogKnowledge() {
  return useKnowledgeMutation((catalogID, _input: void) =>
    apiFetch<void>(path(catalogID), { method: "DELETE" }),
  );
}

/** useKnowledgeAction checks now, accepts the held update or discards it. */
export function useKnowledgeAction() {
  return useKnowledgeMutation((catalogID, action: "check" | "accept" | "discard") =>
    apiFetch<KnowledgeCheckResult | void>(`${path(catalogID)}/${action}`, { method: "POST" }),
  );
}

/** useVendorPageVisibility hides a vendor page or restores it. */
export function useVendorPageVisibility() {
  return useKnowledgeMutation((catalogID, input: { slug: string; action: "hide" | "restore" }) =>
    apiFetch<void>(`${path(catalogID)}/pages/${encodeURIComponent(input.slug)}/${input.action}`, { method: "POST" }),
  );
}
