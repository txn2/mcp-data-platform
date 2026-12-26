import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { bulk, sayBulk, toastWithUndo } from "@/api/changes";
import { useServerList } from "@/api/list";
import { homeZone } from "@/lib/fieldTime";
import type { ListState } from "@/lib/list";
import { apiFetch } from "../client";
import type { CallActivity } from "./dashboard";
import type { ToolEffect } from "./enrichmentRules";

// The tools assistants use (#3441 to #3444): the list, the page of one tool,
// hiding, and running it.

export interface HiddenBy {
  /** Its own name, a rule that fits its name, or the configuration file's list of shown tools. */
  why: "name" | "rule" | "file";
  rule?: string;
}

export interface ToolRow {
  /** What assistants call it. */
  name: string;
  title: string;
  description: string;
  /** Missing when nobody here rewrote the description. */
  changed?: { by: string; at: string };
  kind: string;
  kind_name: string;
  effect: ToolEffect;
  connection: string;
  /** Assistants choose the connection with each call. */
  connection_chosen: boolean;
  /** Of the last 24 hours, as `failed` and `held`. */
  calls: number;
  failed: number;
  held: number;
  fails_often: boolean;
  /** How many personas may use it. */
  personas: number;
  hidden?: HiddenBy;
}

interface ToolFacts {
  /** Calls are recorded on this server. */
  counted: boolean;
  /** The configuration file decides which tools are shown. */
  read_only: boolean;
}

export interface ToolsAnswer extends ToolFacts {
  personas_total: number;
}

export interface ToolAccess {
  persona: string;
  name: string;
  may: boolean;
  /** The rule that decided. */
  rule?: string;
  forbidden: boolean;
  /** Its rules allow the tool, and no connection of it. */
  no_connection: boolean;
  /** Missing on a server without a directory. */
  people?: number;
}

export interface ToolPage extends ToolRow, ToolFacts {
  original: string;
  original_from: "tool" | "file";
  text_key: string;
  text_version?: string;
  arguments: unknown;
  /** Arguments the platform adds, which the tool does not get. */
  added: string[];
  access: ToolAccess[];
  /** The other tools the same rule hides. */
  also_hidden: { name: string; title: string }[];
  connections: string[];
  run_as: RunAsLimits;
}

/** What of a tool cannot be run with the rights of a persona. */
export interface RunAsLimits {
  /** Nothing of it can. */
  never: boolean;
  /** The argument that decides, and its values that cannot be used. */
  argument?: string;
  refused: string[];
  why?: string;
}

export type ToolActivity = Omit<CallActivity, "tools" | "other">;

const TOOLS = ["tools"] as const;
const one = (name: string, rest: string) => `/tools/${encodeURIComponent(name)}${rest}`;
const byName = { in: "items", id: (t: ToolRow) => t.name };

export const useToolList = (state: ListState, perPage?: number, enabled = true) =>
  useServerList<ToolRow, ToolsAnswer>({ queryKey: [...TOOLS, "list"], path: "/tools/list", rows: byName, state, admin: true, perPage, enabled });

export const useToolPage = (name: string) => useQuery({ queryKey: [...TOOLS, "page", name], queryFn: () => apiFetch<ToolPage>(one(name, "/page")) });

export const useToolActivity = (name: string, at: string) =>
  useQuery({ queryKey: [...TOOLS, "activity", name, at], queryFn: () => apiFetch<ToolActivity>(one(name, `/activity?${new URLSearchParams({ at, tz: homeZone() })}`)), refetchInterval: 60_000 });

export type Showing = "hide" | "show";
const BACK: Record<Showing, Showing> = { hide: "show", show: "hide" };
const DID: Record<Showing, string> = { hide: "hidden from assistants", show: "shown to assistants again" };

export interface ShowingChange {
  action: Showing;
  tools: Pick<ToolRow, "name" | "title">[];
}

/** Hides tools from assistants, or shows them again, with Undo. */
export function useShowing() {
  const qc = useQueryClient();
  const refresh = () => Promise.all([TOOLS, ["config"]].map((queryKey) => qc.invalidateQueries({ queryKey })));
  const send = (action: Showing, names: string[]) => bulk("/tools/bulk", action, names, undefined, apiFetch);
  return useMutation({
    mutationFn: ({ action, tools }: ShowingChange) => send(action, tools.map((t) => t.name)),
    onSuccess: (result, { action, tools }) => {
      const only = tools.length === 1 && result.applied.length === 1 ? tools[0] : undefined;
      const said = only ? `“${only.title}” is ${DID[action]}` : sayBulk(result, ["tool", "tools"], DID[action]);
      toastWithUndo(said, result.applied.length ? () => send(BACK[action], result.applied) : undefined, () => void refresh());
      return refresh();
    },
  });
}

export interface AnswerPart {
  type: "text" | "image" | "audio" | "file" | "link";
  text?: string;
  /** base64 */
  data?: string;
  mime?: string;
  name?: string;
  size?: number;
  uri?: string;
}

export interface ToolAnswer {
  outcome: "worked" | "failed" | "refused" | "held";
  reason?: string;
  message?: string;
  hint?: string;
  /** Missing when no request could be filed. */
  approval_id?: string;
  took_ms: number;
  persona?: string;
  /** With whose rights the call was made, as a sentence. Nothing ran where it was refused. */
  rights?: string;
  content?: AnswerPart[] | null;
  structured?: unknown;
  /** What the platform added, beside the tool's own answer. */
  added?: { key: string; title: string; value: unknown }[] | null;
  rows?: number;
  cut: boolean;
  limit?: number;
}

/** Runs a tool for real. Leave `persona` out for the reader's own access. */
export const runTool = (name: string, body: { arguments: Record<string, unknown>; persona?: string }, signal: AbortSignal) =>
  apiFetch<ToolAnswer>(one(name, "/try"), { method: "POST", body: JSON.stringify(body), signal });

/** The numbers of the tools change with every run. */
export function useRan() {
  const qc = useQueryClient();
  return () => void Promise.all([[...TOOLS, "activity"], [...TOOLS, "list"], ["audit"]].map((queryKey) => qc.invalidateQueries({ queryKey })));
}

/** The names and rules that hide tools. */
export interface HidingRules {
  rules: { rule: string; is_name: boolean; tools: { name: string; title: string }[] }[];
  /** The tools the configuration file lists as the only ones shown. */
  only: string[];
  read_only: boolean;
  version?: string;
  changed_by?: string;
  changed_at?: string;
}

/** What the list of hidden tools is saved as. */
export const HIDDEN_KEY = "tools.deny";

export const useHidingRules = () => useQuery({ queryKey: [...TOOLS, "hidden"], queryFn: () => apiFetch<HidingRules>("/tools/hidden") });
