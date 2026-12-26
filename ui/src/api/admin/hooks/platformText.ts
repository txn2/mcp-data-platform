import { useMutation, useQueryClient } from "@tanstack/react-query";

import { basedOn, toastWithUndo } from "@/api/changes";
import { apiFetch } from "../client";

// The texts and lists an administrator writes over what the platform came with:
// descriptions of tools, the agent instructions, the platform's description and
// the hidden tools. Each save is an entry of the Change Log, and its number is
// what the next save is based on.

const entry = (key: string) => `/config/entries/${encodeURIComponent(key)}`;

interface Saved {
  version?: string;
}

export const writeText = (key: string, value: string, version?: string) => apiFetch<Saved>(entry(key), { method: "PUT", headers: basedOn(version), body: JSON.stringify({ value }) });
export const restoreOriginal = (key: string, version?: string) => apiFetch<void>(entry(key), { method: "DELETE", headers: basedOn(version) });

/** The pages that set or show these texts. */
export function useTextsChanged() {
  const qc = useQueryClient();
  return () => Promise.all([["config"], ["tools"], ["system", "info"]].map((queryKey) => qc.invalidateQueries({ queryKey })));
}

export interface TextChange {
  /** The text to use, or undefined for the original. */
  value?: string;
  /** What is replaced, undefined when the original is used. */
  now?: string;
  /** What the change is based on. Left out, it replaces whatever is there. */
  version?: string;
  said: string;
}

/** Saves a text, or brings the original back, with Undo. */
export function useSaveText(key: string) {
  const refresh = useTextsChanged();
  return useMutation({
    mutationFn: async ({ value, now, version }: TextChange) => {
      const made = value === undefined ? await restoreOriginal(key, version) : await writeText(key, value, version);
      return { version: made?.version, undo: () => (now === undefined ? restoreOriginal(key, made?.version) : writeText(key, now, made?.version)) };
    },
    onSuccess: ({ undo }, { said }) => {
      toastWithUndo(said, undo, () => void refresh());
      return refresh();
    },
  });
}
