import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import type { UndoTicket } from "@/api/changes";
import type { ReportLook } from "@/pages/projects/reports/reportAddress";
import { apiFetch } from "../client";

// Reports kept under a name (#3739). One holds the choices and never a figure:
// each reader gets the figures of what they have access to.

export interface SavedReport {
  id: string;
  name: string;
  look: ReportLook;
  owner: { email: string; name: string };
  /** Who else opens it: nobody, the team of a project, or everyone. */
  shared: "" | "project" | "everyone";
  /** That project, for a reader who has access to it. */
  shared_with?: { id: string; name: string };
  can_change: boolean;
  /** Its owner, and an administrator when it is shared. */
  can_delete: boolean;
}

export type SavedInput = Pick<SavedReport, "name" | "look" | "shared"> & { project?: string };

const KEY = ["saved-reports"] as const;
const PATH = "/reports";
/** Which saved report the choices came from is of the address, and no choice of a report. */
const sent = ({ look, ...rest }: Partial<SavedInput>) => JSON.stringify({ ...rest, ...(look && { look: { ...look, saved: undefined } }) });
const of = (id: string) => `${PATH}/${encodeURIComponent(id)}`;

export const useSavedReports = (enabled = true) => useQuery({ queryKey: KEY, queryFn: () => apiFetch<{ reports: SavedReport[] }>(PATH), select: (r) => r.reports, enabled });

/** Reads the saved reports again. */
export function useSavedAgain() {
  const qc = useQueryClient();
  return () => void qc.invalidateQueries({ queryKey: KEY });
}

function useChange<T, R>(send: (given: T) => Promise<R>) {
  const again = useSavedAgain();
  return useMutation({ mutationFn: send, onSettled: again });
}

export const useSaveReport = () => useChange<SavedInput, SavedReport>((input) => apiFetch<SavedReport>(PATH, { method: "POST", body: sent(input) }));
export const useChangeReport = () => useChange<Partial<SavedInput> & { id: string }, SavedReport>(({ id, ...change }) => apiFetch<SavedReport>(of(id), { method: "PATCH", body: sent(change) }));
export const useDeleteReport = () => useChange<string, { undo?: UndoTicket }>((id) => apiFetch<{ undo?: UndoTicket }>(of(id), { method: "DELETE" }));
