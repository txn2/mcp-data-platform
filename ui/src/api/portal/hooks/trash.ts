import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";

import { bulk, type BulkResult } from "@/api/changes";
import { useServerList } from "@/api/list";
import type { ListState } from "@/lib/list";
import { apiFetch } from "../client";

// What was deleted and can still be brought back (#3357): assets, collections,
// views and files.

export type TrashKind = "asset" | "collection" | "view" | "resource";

/** Where a file was kept. */
export interface TrashPlace {
  scope: string;
  scope_id?: string;
  path?: string;
  filename?: string;
}

export interface TrashRow {
  kind: TrashKind;
  id: string;
  name: string;
  content_type?: string;
  file_kind?: string;
  size_bytes?: number;
  owner_email?: string;
  /** Missing for things deleted before this was recorded. */
  deleted_by?: string;
  deleted_at: string;
  purge_at: string;
  days_left: number;
  /** How many assets a collection holds. */
  assets?: number;
  versions?: number;
  /** How many other things link to it. */
  links?: number;
  place?: TrashPlace;
  may_restore: boolean;
}

/** What names one thing in Trash: the kinds have ids of their own. */
export const trashId = ({ kind, id }: Pick<TrashRow, "kind" | "id">) => `${kind}:${id}`;

const TRASH = ["library", "trash"];

const EVERYONE = "everyone=true";

export const useTrashList = (state: ListState, everyone: boolean) =>
  useServerList<TrashRow, { retention_days: number }>({ queryKey: TRASH, path: `/trash/list${everyone ? `?${EVERYONE}` : ""}`, state, people: ["owner", "deleted_by"] });

/** Everything that shows what is in Trash, or what came back from it. */
export function againTrash(qc: QueryClient) {
  for (const key of ["library", "assets", "asset", "collections", "collection", "views", "resources", "projects"]) void qc.invalidateQueries({ queryKey: [key] });
}

/** Brings things back, or removes them for good. */
export function useChangeTrash() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ action, ids }: { action: "restore" | "purge"; ids: string[] }): Promise<BulkResult> => bulk("/trash/bulk", action, ids),
    onSettled: () => againTrash(qc),
  });
}

interface Emptied {
  removed: number;
  skipped: { id: string; reason: string }[];
  left: number;
}

/** Removes everything of the reader's for good. The server does a part at a time. */
export function useEmptyTrash(onStep: (left: number) => void) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async () => {
      const sum: Omit<Emptied, "left"> = { removed: 0, skipped: [] };
      for (;;) {
        const step = await apiFetch<Emptied>("/trash/empty", { method: "POST" });
        sum.removed += step.removed;
        sum.skipped = step.skipped;
        if (step.left === 0 || step.removed === 0) return sum;
        onStep(step.left);
      }
    },
    onSettled: () => againTrash(qc),
  });
}

/** What a deleted collection holds. `hidden` are the ones the reader cannot open. */
export function useTrashedCollection(id: string) {
  return useQuery({
    queryKey: [...TRASH, "collection", id],
    queryFn: () => apiFetch<{ items: { id: string; name: string; content_type?: string }[]; total: number; hidden: number }>(`/trash/collection/${encodeURIComponent(id)}/assets`),
  });
}

/** Where the content of a deleted asset or file is read. */
export const trashContent = ({ kind, id }: Pick<TrashRow, "kind" | "id">) => `/trash/${kind}/${encodeURIComponent(id)}/content`;

const REMOVE: Record<TrashKind, (ids: string[]) => Promise<unknown>> = {
  asset: (ids) => apiFetch("/assets/bulk", { method: "POST", body: JSON.stringify({ action: "delete", asset_ids: ids }) }),
  collection: (ids) => bulk("/collections/bulk", "trash", ids),
  resource: (ids) => bulk("/resources/bulk", "trash", ids),
  view: (ids) => Promise.all(ids.map((id) => apiFetch(`/views/${encodeURIComponent(id)}`, { method: "DELETE" }))),
};

/** Puts things that were just restored back into Trash. */
export function trashAgain(rows: Pick<TrashRow, "kind" | "id">[]): Promise<unknown> {
  const kinds = [...new Set(rows.map((r) => r.kind))];
  return Promise.all(kinds.map((kind) => REMOVE[kind](rows.filter((r) => r.kind === kind).map((r) => r.id))));
}
