import { useQuery } from "@tanstack/react-query";

import type { ServerList } from "@/api/list";
import { apiFetch, ApiError } from "../portal/client";
import { one, pathOf } from "./keys";
import type { FileNow, SourceKind } from "./of";

// What a webhook and a data event can be set to (#3412, #3413).

export interface EventSource {
  name: string;
  /** What a form is called. */
  title?: string;
  kind: SourceKind;
  enabled: boolean;
  /** In the last 7 days. */
  events: number;
  last_at?: string;
  /** The environments with a webhook for it. "" is the one without an environment. */
  used: string[];
}

export const findSources = (id: string, q: string, signal?: AbortSignal) =>
  apiFetch<ServerList<EventSource>>(pathOf(id, `/event-sources/list?${new URLSearchParams({ q, per_page: "100" })}`), { signal });

export interface LastEvent {
  event: { id?: string; received_at?: string; body?: unknown } & Record<string, unknown>;
  /** The questions of a form whose answers are left out here. */
  encrypted?: string[] | null;
  too_large?: boolean;
}

const NONE = 404;

/** The newest event of a source, null when none has arrived. What it holds came from outside. */
export const useLastEvent = (id: string, source: string | undefined) =>
  useQuery({
    queryKey: [...one(id), "last-event", source],
    queryFn: () => apiFetch<LastEvent>(pathOf(id, `/event-sources/${encodeURIComponent(source!)}/last`)).catch((err: unknown) => {
      if (err instanceof ApiError && err.status === NONE) return null;
      throw err;
    }),
    enabled: source !== undefined,
  });

/** The file that a pasted reference names. */
export const readHandlerFile = (id: string, ref: string) => apiFetch<FileNow>(pathOf(id, `/handler-file?${new URLSearchParams({ ref })}`));
