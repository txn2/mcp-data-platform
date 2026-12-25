import * as React from "react";

import { readSource, useSaveSource } from "@/api/admin/hooks/webhookEditor";
import type { WebhookSource } from "@/api/admin/types";
import { useSavedFirst } from "@/components/patterns/SavedFirst";
import { theirChanges } from "./changes";
import { bodyOf, draftOf, waitsForPerson, type Draft } from "./draft";
import { sayRefusal, type Refusal } from "./refusal";
import type { SourceDraft } from "./useSourceDraft";

export interface SavedSource {
  source: WebhookSource;
  /** Puts the earlier settings back. Missing where a secret was replaced, or let go for another mail server. */
  undo?: () => Promise<unknown>;
}

/** Saving the source: what goes there, what is refused, and somebody who saved first. */
export function useSavingSource(saved: WebhookSource | undefined, { start, draft, take }: SourceDraft) {
  const save = useSaveSource();
  const [refused, setRefused] = React.useState<Refusal | null>(null);
  const [done, setDone] = React.useState<SavedSource | null>(null);
  const [first] = React.useState(() => ({ version: saved?.version ?? "", draft: start }));
  const saving = useSavedFirst<{ version: string; draft: Draft }>({
    start: first,
    read: async () => { const source = await readSource(draft.name); return { version: source.version, draft: draftOf(source) }; },
    differ: (was, theirs) => theirChanges(was.draft, theirs.draft),
    onTheirs: (theirs) => take(theirs.draft),
  });
  const isNew = !saved;
  const { name } = draft;
  const send = async () => {
    setRefused(null);
    // Nobody can turn it on before the other person has entered the password.
    const sent = waitsForPerson(start, draft) ? { ...draft, enabled: false } : draft;
    try {
      const source = await save.mutateAsync({ name, version: isNew ? undefined : saving.based.version, body: bodyOf(sent, isNew) });
      const undo = !isNew && draft.secret === null && !waitsForPerson(start, draft) ? () => save.mutateAsync({ name, version: source.version, body: bodyOf(start, false) }) : undefined;
      setDone({ source, undo });
    } catch (error) {
      if (!(await saving.caught(error).catch(() => false))) setRefused(sayRefusal(error, draft));
    }
  };
  return { send: () => void send(), busy: save.isPending, refused, done, clash: saving.note };
}
