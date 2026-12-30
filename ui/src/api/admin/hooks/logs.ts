import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import type { AttributeType } from "@/api/portal/hooks/attributes";
import { LOGS, type Log } from "@/api/portal/hooks/logs";
import { apiFetch } from "../client";
import type { AttributeInput } from "./attributeGroups";

// The logs as administrators define them (#3712).

/** An attribute that a field of a log can be compared with. */
export interface Connectable {
  attribute: string;
  label: string;
  /** The name of its group, since two groups can have an attribute of the same name. */
  group: string;
  type: AttributeType;
}

export interface LogsSettings {
  logs: Log[];
  connectable: Connectable[];
}

/** `key` is left out for a new field. */
export type LogFieldInput = Omit<AttributeInput, "new"> & { key?: string };

export type LogInput = Pick<Log, "label" | "description" | "on" | "every_project" | "others" | "budget"> & { fields: LogFieldInput[] };

const ADMIN_LOGS = ["admin-logs"] as const;
const PATH = "/logs";

export const useAdminLogs = () => useQuery({ queryKey: ADMIN_LOGS, queryFn: () => apiFetch<LogsSettings>(PATH) });

function useChange<V, R>(send: (value: V) => Promise<R>) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: send,
    onSettled: () => Promise.all([ADMIN_LOGS, LOGS].map((queryKey) => qc.invalidateQueries({ queryKey }))),
  });
}

/** `accepted` takes a name that looks like one in use. */
export const useSaveLog = () =>
  useChange(({ key, log, accepted = false }: { key?: string; log: LogInput; accepted?: boolean }) =>
    apiFetch<Log>(key ? `${PATH}/${encodeURIComponent(key)}` : PATH, { method: key ? "PUT" : "POST", body: JSON.stringify({ log, new: accepted }) }));

export const useDeleteLog = () => useChange((key: string) => apiFetch<unknown>(`${PATH}/${encodeURIComponent(key)}`, { method: "DELETE" }));
