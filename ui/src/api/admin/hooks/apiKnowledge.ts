import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { basedOn, toastWithUndo } from "@/api/changes";
import { apiFetch } from "../client";

// A catalog's vendor knowledge (#2880): the archive of pages and automations
// its vendor publishes, imported while a connection of the catalog is
// trusted. The shapes mirror internal/admin/apiknowledgeapi and
// internal/apiknowledge.

export type KnowledgeItemChange = "added" | "changed" | "removed";

/** KnowledgeChangeItem is one page or automation an update adds, changes or removes. */
export interface KnowledgeChangeItem {
  name: string;
  /** Of a page. */
  title?: string;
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
  summary?: string;
  version: number;
  status: "serving" | "held" | "skipped";
  reason?: string;
  hidden: boolean;
}

export interface KnowledgeAutomationView {
  name: string;
  kind: "template" | "library";
  description?: string;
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
  /** Left out: the portal looks only when it is asked to. */
  next_check_at?: string;
  last_checked_at?: string;
  last_result: "" | "unchanged" | "applied" | "held" | "failed" | "untrusted";
  last_error?: string;
  last_applied_at?: string;
  updated_by?: string;
  /** Changes with every save of the settings. */
  revision?: string;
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
const key = (catalogID: string) => ["api-catalogs", "one", catalogID, "knowledge"] as const;

export const readKnowledge = (catalogID: string) => apiFetch<CatalogKnowledge>(path(catalogID));

export const useCatalogKnowledge = (catalogID: string, enabled = true) =>
  useQuery({ queryKey: key(catalogID), queryFn: () => readKnowledge(catalogID), enabled });

/** The page, and what the portal says about the knowledge elsewhere, read again. */
function useRefresh(catalogID: string) {
  const qc = useQueryClient();
  return () => Promise.all([["api-catalogs", "one", catalogID], ["knowledge-pages"], ["vendor-templates"]].map((queryKey) => qc.invalidateQueries({ queryKey })));
}

/** Sets it up or changes it. The settings of before can be put back, an address only by typing it again. */
export function useSaveKnowledge(catalogID: string) {
  const refresh = useRefresh(catalogID);
  const put = (input: CatalogKnowledgeInput, revision?: string) =>
    apiFetch<CatalogKnowledge>(path(catalogID), { method: "PUT", headers: basedOn(revision), body: JSON.stringify(input) });
  return useMutation({
    mutationFn: async ({ was, input }: { was: CatalogKnowledge; input: CatalogKnowledgeInput }) => ({ was, input, now: await put(input, was.revision) }),
    onSuccess: ({ was: { hold, refresh_interval_seconds, configured }, input, now }) => {
      void refresh();
      if (input.url === undefined && configured) toastWithUndo("The changes are saved", () => put({ hold, refresh_interval_seconds }, now.revision), () => void refresh());
    },
  });
}

export function useRemoveKnowledge(catalogID: string) {
  const refresh = useRefresh(catalogID);
  return useMutation({ mutationFn: (revision?: string) => apiFetch(path(catalogID), { method: "DELETE", headers: basedOn(revision) }), onSettled: refresh });
}

/** Reads the file of the vendor now. It goes on when the page is closed. */
export function useLookForKnowledge(catalogID: string) {
  const refresh = useRefresh(catalogID);
  return useMutation({ mutationKey: [...key(catalogID), "look"], mutationFn: () => apiFetch<KnowledgeCheckResult>(`${path(catalogID)}/check`, { method: "POST" }), onSettled: refresh });
}

/** Uses the update that waits, or throws it away. Somebody else may have decided first. */
export function useDecideKnowledge(catalogID: string) {
  const refresh = useRefresh(catalogID);
  return useMutation({
    mutationFn: ({ change, use }: { change: string; use: boolean }) => apiFetch(`${path(catalogID)}/${use ? "accept" : "discard"}?change=${encodeURIComponent(change)}`, { method: "POST" }),
    onSettled: refresh,
  });
}

/** Hides a page of the vendor, or shows it again. */
export function useHideVendorPage(catalogID: string) {
  const refresh = useRefresh(catalogID);
  const set = (slug: string, hide: boolean) => apiFetch(`${path(catalogID)}/pages/${encodeURIComponent(slug)}/${hide ? "hide" : "restore"}`, { method: "POST" });
  return useMutation({
    mutationFn: ({ slug, hide }: { slug: string; hide: boolean; said: string }) => set(slug, hide),
    onSuccess: (_, { slug, hide, said }) => {
      void refresh();
      toastWithUndo(said, () => set(slug, !hide), () => void refresh());
    },
  });
}
