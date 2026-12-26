import { useMemo, useRef, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { refusedField, toastWithUndo } from "@/api/changes";
import { againPrompts, changePrompt, createPrompt, readPrompt } from "@/api/prompts/prompts";
import type { PromptDetail, SavedPrompt } from "@/api/prompts/types";
import { useWriting, type Based } from "@/pages/knowledge/parts/Writing";
import { useAuthStore } from "@/stores/auth";
import { settledGroup } from "../parts/useGroupSource";
import { toPrompt, type Home, type Navigate } from "../parts/words";
import { blank, changedFields, codeOf, draftOf, newFields, newText, type Draft } from "./draft";
import { sayCreated, saySaved } from "./said";

/** What a page of a prompt is about: a new one, or one that is saved. */
export interface About {
  /** What is saved now. Left out for a new prompt. */
  saved?: PromptDetail;
  /** With an administrator's rights: for others, and with who can use it. */
  admin: boolean;
}

const basedOnSaved = (p: PromptDetail): Based<Draft> => ({ value: draftOf(p), versions: { prompt: p.base_version } });

function useMe() {
  return useAuthStore((s) => s.user?.email ?? "");
}

/** What is typed about a prompt, and saving it. */
export function usePromptWriting({ saved, admin, home, onNavigate }: About & { home: Home; onNavigate: Navigate }) {
  const qc = useQueryClient();
  const me = useMe();
  const made = useRef<SavedPrompt | null>(null);
  const [refusal, setRefusal] = useState<{ field: string; message: string } | null>(null);
  const start = useMemo<Based<Draft>>(() => (saved ? basedOnSaved(saved) : { value: blank(admin, me), versions: {} }), [saved, admin, me]);

  const placeAfter = (p?: { id: string }) => (p ? toPrompt(p.id, home) : home);

  const create = async (d: Draft) => {
    const p = await createPrompt({ ...newFields(d, admin), collection_id: await settledGroup(d.group) }, admin);
    toastWithUndo(sayCreated(p), undefined, () => {});
    return p;
  };
  const change = async (id: string, d: Draft, based: Based<Draft>) => {
    const fields = changedFields(d, based.value, admin);
    const p = await changePrompt(id, { ...fields, ...(fields.collection_id && { collection_id: await settledGroup(fields.collection_id) }) }, based.versions.prompt, admin);
    // A text that waits is not in use, so there is nothing to put back.
    const before = changedFields({ ...based.value, approve: true, note: "" }, d, admin);
    const undo = p.pending_version ? undefined : () => changePrompt(id, before, p.base_version, admin);
    toastWithUndo(saySaved(p, { fields, was: based.value, now: d }), undo, () => void againPrompts(qc));
    return p;
  };
  const onSend = async (d: Draft, based: Based<Draft>) => {
    setRefusal(null);
    try {
      made.current = saved ? await change(saved.id, d, based) : await create(d);
    } catch (error) {
      const field = refusedField(error);
      if (field) setRefusal({ field, message: (error as Error).message });
      throw error;
    }
    void againPrompts(qc);
  };
  const state = useWriting<Draft>({
    draftKey: `prompt:${saved?.id ?? "new"}${admin ? ":admin" : ""}`,
    start,
    fresh: !saved,
    // The form itself says when the text is too long. One from an earlier release may stay as it is.
    max: Infinity,
    onSend,
    onRead: saved && (async () => basedOnSaved(await readPrompt(saved.id, admin))),
    onDone: () => onNavigate(placeAfter(made.current ?? saved), { replace: made.current !== null }),
  });
  return {
    ...state,
    /** What the server refused about one field, until something is changed. */
    refused: (field: string) => (refusal?.field === field ? refusal.message : undefined),
    change: (part: Partial<Draft>) => {
      setRefusal(null);
      state.change(part);
    },
    /** The name for assistants, also while it is made from the title. */
    code: codeOf(state.value),
    /** A text or values that will wait for an administrator. */
    waits: saved?.library === true && state.value.scope !== "personal" && !state.value.approve && newText(changedFields(state.value, state.based.value, admin)),
  };
}

export type PromptWriting = ReturnType<typeof usePromptWriting>;
