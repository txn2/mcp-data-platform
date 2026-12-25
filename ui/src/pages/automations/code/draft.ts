import { dropDraft, keepDraft, readDraft } from "@/lib/drafts";

// Code that somebody changed and has not saved. It is kept in this browser, so
// that it is still there after a look at the runs or the flow.

export interface CodeDraft {
  text: string;
  /** The version it was made from. */
  version: number;
}

const keyOf = (id: string) => `automation-code:${id}`;

export const readCode = (id: string): CodeDraft | null => readDraft<CodeDraft>(keyOf(id))?.value ?? null;
export const keepCode = (id: string, draft: CodeDraft): void => keepDraft(keyOf(id), draft);
export const dropCode = (id: string): void => dropDraft(keyOf(id));

/** Whether there are changes that are not in a version yet. */
export function hasDraft(id: string, saved: string): boolean {
  const draft = readCode(id);
  return draft !== null && draft.text !== saved;
}
