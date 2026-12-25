import { useMutation, useQuery } from "@tanstack/react-query";

import type { ServerList } from "@/api/list";
import type { CallCondition, CallHandlerKind } from "../admin/hooks/connectionHandlers";
import { CONNECTIONS, type ListedConnection } from "../admin/hooks/connectionList";
import { apiFetch } from "../admin/client";

// Trying a policy, a transform or a watch before it is saved (#3414). Nothing is
// sent, counted or kept.

export interface TryAsked {
  kind: CallHandlerKind;
  connection: string;
  /** The saved one that is changed. */
  handler?: string;
  operations: string[];
  personas: string[];
  users: string[];
  conditions: CallCondition[];
  args: Record<string, unknown>;
  timeout_ms?: number;
  on_failure?: string;
  items_path?: string;
  /** Tries the newest version, as it is after saving with the approval. */
  approve: boolean;
  /** What a transform is tried on. */
  answer?: unknown;
}

interface CodeError {
  message: string;
  line?: number;
}

export interface TriedCall {
  id: string;
  at: string;
  person: string;
  operation: string;
  /** The start of what was sent. */
  line?: string;
  does: "sent" | "refused" | "waits" | "starts" | "nothing";
  /** What the person would read. */
  says?: string;
  error?: CodeError;
  approvers?: string[];
}

export interface Tried {
  version: number;
  calls: TriedCall[] | null;
  /** Calls that fit, and whose contents were not kept. */
  not_kept: number;
  answer?: unknown;
  error?: CodeError;
  problem?: "none_approved" | "no_function";
}

export const useCallTry = (automation: string) =>
  useMutation({ mutationFn: (asked: TryAsked) => apiFetch<Tried>(`/scripts/${encodeURIComponent(automation)}/call-try`, { method: "POST", body: JSON.stringify(asked) }) });

/** Connections to work on, by a part of their name. */
export const findConnections = (q: string, signal?: AbortSignal) =>
  apiFetch<ServerList<ListedConnection>>(`/connection-instances/list?${new URLSearchParams({ q, per_page: "100" })}`, { signal });

const star = (pattern: string) => new RegExp(`^${pattern.split("*").map((x) => x.replace(/[.+?^${}()|[\]\\]/g, "\\$&")).join(".*")}$`);

/** The connections that a name with * stands for now. */
export const useConnectionsLike = (pattern: string) =>
  useQuery({
    queryKey: [...CONNECTIONS, "like", pattern],
    // The server searches for the longest piece of the name, and the rest is compared here.
    queryFn: async () => {
      const [longest = ""] = pattern.split("*").sort((a, b) => b.length - a.length);
      const { items, total } = await findConnections(longest);
      return { fit: items.filter((c) => star(pattern).test(c.name)), all: items.length >= total };
    },
    enabled: pattern !== "",
  });
