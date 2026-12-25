import { useQuery, useQueryClient } from "@tanstack/react-query";

import { apiFetch } from "../client";
import type { ChangeDetail } from "./changes";

// The two texts that assistants read first: what this platform is about
// (#3445) and how to work here (#3446). They are saved with platformText.ts.

export type TextName = "description" | "instructions";

/** A persona with a text of its own. */
export interface PersonaText {
  name: string;
  title: string;
  does: "replaces" | "before" | "after";
  text: string;
}

/** A name in the text that looks like a tool and is none. `use` is the tool that took its place. */
export interface UnknownTool {
  name: string;
  use?: string;
}

/** What the platform tells assistants by itself. */
export interface PlatformRule {
  tool: string;
  short: string;
  text: string;
}

export interface PlatformText {
  key: string;
  value: string;
  origin: "portal" | "file" | "none";
  /** The text of the server's configuration file, empty for none. */
  original: string;
  editable: boolean;
  version: string;
  changed_by?: string;
  changed_at?: string;
  max_bytes?: number;
  /** The name of the platform. */
  platform: string;
  personas: PersonaText[];
  unknown_tools: UnknownTool[];
  rules?: PlatformRule[];
}

export interface TextVersion {
  /** Its change in the Change log, or "original" for the text before the first change. */
  id: string;
  at?: string;
  by?: string;
  start: string;
  /** The original was used again. */
  original: boolean;
}

const path = (name: TextName, more = "") => `/texts/${name}${more}`;
const TEXTS = ["config", "texts"] as const;

const textQuery = (name: TextName) => ({ queryKey: [...TEXTS, name], queryFn: () => apiFetch<PlatformText>(path(name)) });

export const usePlatformText = (name: TextName) => useQuery(textQuery(name));

/** Reads it again, unless it was read within `staleTime`. */
export function useReadText(name: TextName) {
  const qc = useQueryClient();
  return (staleTime = 0) => qc.fetchQuery({ ...textQuery(name), staleTime });
}

export const useTextVersions = (name: TextName) => useQuery({ queryKey: [...TEXTS, name, "versions"], queryFn: () => apiFetch<{ items: TextVersion[]; total: number }>(path(name, "/versions")) });

/** The whole text of an earlier version. */
export const useTextOfVersion = (id: string, enabled: boolean) => useQuery({ queryKey: ["config", "changes", "text", id], queryFn: () => apiFetch<ChangeDetail>(`/config/changes/${encodeURIComponent(id)}`), enabled });

/** The names in a text that is not saved yet which look like tools and are none. */
export const useUnknownTools = (name: TextName, value: string, enabled: boolean) =>
  useQuery({
    queryKey: ["texts", "check", name, value],
    queryFn: ({ signal }) => apiFetch<{ unknown_tools: UnknownTool[] }>(path(name, "/check"), { method: "POST", body: JSON.stringify({ value }), signal }).then((found) => found.unknown_tools),
    enabled,
    // The last answer stays while the next one is on its way.
    placeholderData: (before) => before,
    gcTime: 0,
  });
