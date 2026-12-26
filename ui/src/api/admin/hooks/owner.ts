import type { BulkResult, UndoTicket } from "@/api/changes";
import { apiFetch } from "../client";

// Giving somebody's assets and collections to somebody else (#3449, #3450).

export type OwnedKind = "asset" | "collection";

export interface Given {
  email: string;
  /** The present owner can still open them. */
  keep_access: boolean;
}

/** Up to 500 at once. The answer says what became of each. */
export const giveTo = (kind: OwnedKind, ids: string[], given: Given) =>
  apiFetch<BulkResult & { undo?: UndoTicket }>(`/${kind}s/owner`, { method: "POST", body: JSON.stringify({ ids, ...given }) });
