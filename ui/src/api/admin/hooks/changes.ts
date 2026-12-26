import { useMutation } from "@tanstack/react-query";

import { toastWithUndo } from "@/api/changes";
import { listQuery, useListItem, useServerList, type ListPlace, type ServerList } from "@/api/list";
import type { ListState } from "@/lib/list";
import type { OpenRow } from "@/lib/useListAddress";
import { apiFetch } from "../client";
import { restoreOriginal, useTextsChanged, writeText } from "./platformText";

// The Change Log (#3447): who changed what the platform is set to, and using
// an earlier text again.

export type ChangeKind = "setting" | "connection" | "persona" | "tool_description" | "hidden_tools" | "agent_instructions" | "description" | "other";
export type ChangeAction = "created" | "changed" | "deleted" | "original";

export interface Change {
  id: number;
  at: string;
  /** The address of who made it, empty when the log does not say. */
  by: string;
  kind: ChangeKind;
  kind_name: string;
  /** What was changed, as the filter "what" takes it. */
  thing: string;
  name: string;
  action: ChangeAction;
  /** What it did, in a few words. */
  summary: string;
  fields: string[];
  /** Where the thing is set, empty when it is gone or has no page. */
  page: string;
  gone: boolean;
  /** The last change of the thing: it is in use now. */
  newest: boolean;
}

export interface ChangeDetail extends Change {
  /** The log has nothing earlier about the thing. */
  first: boolean;
  /** `before` is missing when the original was in use, `after` when it is again. */
  text?: { before?: string; after?: string };
  tools?: { hidden: string[]; shown: string[]; all: string[] };
  /** An earlier text that can be used again, when it was written, and the one in use, which is missing when that is the original. */
  use?: { key: string; value: string; at: string; version: string; now?: string };
  place: ListPlace;
}

const CHANGES = ["config", "changes"] as const;
const PATH = "/config/changes";

export const useChanges = (state: ListState) =>
  useServerList<Change, { recorded: boolean }>({ queryKey: CHANGES, path: `${PATH}/list`, state, admin: true, people: ["by"], grows: true });

export const useChange = (state: ListState, open: OpenRow, list: ReturnType<typeof useChanges>) =>
  useListItem<ChangeDetail, Change>({ queryKey: CHANGES, path: PATH, admin: true, state, open, list });

/** One change, with its place in the reader's list. */
const readOne = (id: number | string, state: ListState) => apiFetch<ChangeDetail>(`${PATH}/${id}?${listQuery({ ...state, page: 1 })}`);

/** The text a thing has now, and the version a save is based on. */
export interface InUse {
  change: ChangeDetail;
  /** Missing while the original is used. */
  text?: string;
  version: string;
}

function textAfter({ action, text, tools }: ChangeDetail): string | undefined {
  if (action === "original") return undefined;
  return tools ? JSON.stringify(tools.all) : text?.after;
}

/** Reads the newest change of a thing, which somebody else just made. */
async function readInUse(thing: string, state: ListState): Promise<InUse> {
  const { items } = await apiFetch<ServerList<Change>>(`${PATH}/list?${new URLSearchParams({ "f.what": thing, per_page: "1" })}`);
  const change = await readOne(items[0]!.id, state);
  return { change, text: textAfter(change), version: String(change.id) };
}

export interface UseAgain {
  key: string;
  value: string;
  /** What is replaced, as the reader saw it. */
  now?: string;
  version: string;
  /** "The text of November 10 is used again" */
  said: string;
}

/** Uses an earlier text of the platform again. Answers with the change that made, when it could be read. */
export function useUseAgain(state: ListState) {
  const refresh = useTextsChanged();
  return useMutation({
    mutationFn: async ({ key, value, now, version, said }: UseAgain) => {
      const { version: made } = await writeText(key, value, version);
      return { change: made ? await readOne(made, state).catch(() => undefined) : undefined, said, undo: () => (now === undefined ? restoreOriginal(key, made) : writeText(key, now, made)) };
    },
    onSuccess: ({ said, undo }) => {
      toastWithUndo(said, undo, () => void refresh());
      void refresh();
    },
  });
}

export const useInUse = (state: ListState) => useMutation({ mutationFn: (thing: string) => readInUse(thing, state) });
