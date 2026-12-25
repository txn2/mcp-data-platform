import { useQuery, useQueryClient } from "@tanstack/react-query";

import { compareOrdinal } from "@/lib/sortByName";
import { apiFetch } from "../portal/client";
import type { ApprovalRequest } from "../portal/hooks/approvals";
import { one, pathOf, post } from "./keys";

// A form may be opened by people who are not signed in at the version that an
// administrator approved (#3411). Its owner asks for that.

export interface OpenToAll {
  /** The version that people who are not signed in get, 0 for none. */
  approved: number;
  /** An approved version that no release holds yet, 0 for none. */
  ahead: number;
  waiting?: ApprovalRequest;
  /** The newest version was declined, and nobody asked again. */
  declined?: ApprovalRequest;
}

const key = (id: string) => [...one(id), "open-to-all"];

function standOf(requests: ApprovalRequest[], version: number, served: number): OpenToAll {
  const own = requests.filter((r) => r.purpose === "form_public");
  const newest = own.filter((r) => r.version === version).sort((a, b) => compareOrdinal(b.created_at, a.created_at))[0];
  const approved = own.filter((r) => r.status === "approved").map((r) => r.version);
  return {
    approved: Math.max(0, ...approved.filter((v) => v <= served)),
    ahead: Math.max(0, ...approved.filter((v) => v > served)),
    waiting: own.find((r) => r.status === "pending"),
    declined: newest?.status === "denied" ? newest : undefined,
  };
}

/** Which version of the form is approved for everyone, and which one waits: of the newest version and the one that its address answers with. */
export const useOpenToAll = (id: string, version: number, served: number, enabled = true) =>
  useQuery({
    queryKey: key(id),
    queryFn: () => apiFetch<{ requests: ApprovalRequest[] }>(`/approvals?${new URLSearchParams({ script_id: id, kind: "form", per_page: "50" })}`),
    enabled,
    select: ({ requests }) => standOf(requests, version, served),
  });

export const askToOpen = (id: string, version: number, reason: string) => post<ApprovalRequest>("/approvals", { script: id, version, reason });

export function useOpenToAllChanged(id: string) {
  const qc = useQueryClient();
  return () => qc.invalidateQueries({ queryKey: key(id) });
}

/** A preview of the saved version, for the reader only. Nothing that is sent in it is kept. */
export const previewSaved = (id: string) => post<{ url: string }>(pathOf(id, "/form-preview"), {});
