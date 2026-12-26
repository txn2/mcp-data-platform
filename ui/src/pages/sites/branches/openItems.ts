import { useState } from "react";

import type { BranchCheck, MissingPage, OriginalChange } from "@/api/sites/branches";
import { keepDraft, readDraft } from "@/lib/drafts";
import { plural } from "@/lib/values";

// What is still to settle before a branch is released (#3394).

/** The branch has another version of this file, and nobody said which one stays. */
export const isOpen = (c: OriginalChange, kept: string[]) => c.here !== "same" && !kept.includes(c.path);
export const inBoth = (c: OriginalChange) => c.here === "changed";
export const isMissing = (p: MissingPage) => !p.chosen && !p.left_gone;

/** "2 files from step 1 and 1 page from step 2", or "". */
export function stillOpen(check: BranchCheck, kept: string[]): string {
  const files = check.changes.filter((c) => isOpen(c, kept)).length;
  const pages = check.missing_pages.filter(isMissing).length;
  return [files && `${plural(files, "file")} from step 1`, pages && `${plural(pages, "page")} from step 2`].filter(Boolean).join(" and ");
}

export interface KeptFiles {
  paths: string[];
  keep: (path: string) => void;
  ask: (path: string) => void;
}

/**
 * The files whose version in the branch the reader decided to keep. The server
 * has no record of that decision, so this browser keeps it, until the original
 * has another release and the question is a new one.
 */
export function useKeptFiles(check: BranchCheck): KeptFiles {
  const key = `branch-kept:${check.branch}:${check.original_release}`;
  const [state, setState] = useState<{ key: string; paths: string[] }>(() => ({ key, paths: readDraft<string[]>(key)?.value ?? [] }));
  const paths = state.key === key ? state.paths : (readDraft<string[]>(key)?.value ?? []);
  const set = (change: (paths: string[]) => string[]) => {
    const next = change(readDraft<string[]>(key)?.value ?? paths);
    keepDraft(key, next);
    setState({ key, paths: next });
  };
  return { paths, keep: (path) => set((was) => [...was.filter((p) => p !== path), path]), ask: (path) => set((was) => was.filter((p) => p !== path)) };
}
