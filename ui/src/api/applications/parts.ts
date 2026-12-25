import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { bulk, sayBulk, toastWithUndo, type BulkResult } from "@/api/changes";
import type { ServerList } from "@/api/list";
import { apiFetch } from "@/api/portal/client";
import { toast } from "@/lib/toast";
import { appKey, appPath } from "./one";
import type { Finding, PartKind, SiteMode } from "./types";

// What an application is made of (#3373), and how it is linked (#3374).

export interface Candidate {
  kind: "script" | "site" | "source";
  id: string;
  name: string;
  description?: string;
  owner_email?: string;
  updated_at?: string;
  /** The application that has it. A part belongs to one. */
  application?: string;
  /** The environment the site calls, which the application does not have. */
  missing_environment?: string;
}

/** A page of what can become a part, the best match first. */
export const findCandidates = (app: string, text: string, signal?: AbortSignal) =>
  apiFetch<ServerList<Candidate>>(`${appPath(app)}/candidates/list?${new URLSearchParams({ ...(text ? { q: text } : {}), per_page: "50" })}`, { signal });

export const partKey = (kind: PartKind, id: string) => `${kind}:${id}`;

const PARTS = ["part", "parts"] as const;

/** Adds parts or takes them out. What can be put back has Undo, which an asset has not. */
export function useParts(app: string) {
  const qc = useQueryClient();
  const again = () => void qc.invalidateQueries({ queryKey: appKey(app) });
  const send = (action: "add" | "remove", ids: string[], release_mode?: SiteMode) => bulk(`${appPath(app)}/parts/bulk`, action, ids, release_mode && { release_mode });
  return useMutation({
    mutationFn: ({ action, ids, mode }: { action: "add" | "remove"; ids: string[]; mode?: SiteMode; name?: string }) => send(action, ids, mode),
    onSuccess: (result: BulkResult, { action, ids, mode, name }) => {
      again();
      const back = result.applied.filter((id) => !id.startsWith("asset:"));
      const said = name && result.applied.length === 1 && ids.length === 1 ? `${name} was ${action === "add" ? "added" : "removed"}` : sayBulk(result, PARTS, action === "add" ? "added" : "removed");
      if (result.applied.length > 0) toastWithUndo(said, back.length ? () => send(action === "add" ? "remove" : "add", back, mode) : undefined, again);
    },
  });
}

/** Whether a site moves with each release or by itself. */
export function useSiteMode(app: string) {
  const qc = useQueryClient();
  const again = () => void qc.invalidateQueries({ queryKey: appKey(app) });
  const put = (id: string, release_mode: SiteMode) => apiFetch(`${appPath(app)}/parts/site/${encodeURIComponent(id)}`, { method: "PATCH", body: JSON.stringify({ release_mode }) });
  return useMutation({
    mutationFn: ({ id, mode }: { id: string; mode: SiteMode }) => put(id, mode),
    onSuccess: (_answer, { id, mode }) => {
      again();
      toastWithUndo(mode === "coupled" ? "The site is updated with each release" : "The site is updated separately", () => put(id, mode === "coupled" ? "linked" : "coupled"), again);
    },
  });
}

/** Gives the application tables: a new schema or one that is there. */
export function useAddSchema(app: string) {
  const qc = useQueryClient();
  const again = () => void qc.invalidateQueries({ queryKey: appKey(app) });
  return useMutation({
    mutationFn: ({ connection, schema }: { connection: string; schema: string }) => apiFetch(`${appPath(app)}/parts`, { method: "POST", body: JSON.stringify({ kind: "schema", id: `${connection}/${schema}` }) }),
    onSuccess: (_answer, { connection, schema }) => {
      again();
      toastWithUndo("Database tables were added", () => apiFetch(`${appPath(app)}/parts/schema/${encodeURIComponent(`${connection}/${schema}`)}`, { method: "DELETE" }), again);
    },
    onError: (e: Error) => toast({ text: `The tables were not added: ${e.message}` }),
  });
}

export type NodeKind = "script" | "library" | "asset" | "source" | "schema" | "table" | "channel" | "output" | "endpoint" | "site";
export type LinkKind = "event" | "reads" | "writes" | "loads" | "exports" | "refreshes" | "notifies" | "posts" | "calls" | "embeds" | "submits";
export type Differs = "added" | "removed" | "changed" | "unchanged";

export interface AppNode {
  id: string;
  kind: NodeKind;
  label: string;
  /** application, schema or outside */
  group: string;
  part: boolean;
  part_id?: string;
  version?: number;
  was_version?: number;
  /** Its name is made when the automation runs, so nobody knows it before. */
  computed: boolean;
  detail: string[] | null;
  change?: Differs;
}

export interface AppLink {
  from: string;
  to: string;
  kind: LinkKind;
  detail?: string;
  was_detail?: string;
  change?: Differs;
}

export interface AppDiagram {
  version: string;
  compared_with?: string;
  nodes: AppNode[];
  links: AppLink[];
  findings: Finding[] | null;
}

/** How the parts are linked, in the release that runs, in the newest versions, or in one release. */
export function useAppDiagram(app: string, version: string, compare?: string) {
  const q = new URLSearchParams({ version, ...(compare ? { compare } : {}) });
  return useQuery({ queryKey: [...appKey(app), "diagram", version, compare ?? ""], queryFn: () => apiFetch<AppDiagram>(`${appPath(app)}/diagram?${q}`) });
}
