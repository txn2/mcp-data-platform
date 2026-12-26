import * as React from "react";

import { changedLabels } from "./changes";
import type { Draft, DraftAuth, DraftConfig, DraftDatabase, DraftMailbox } from "./draft";

/** What is entered for a source, and how it differs from how it started. */
export function useSourceDraft(first: Draft, secret: (draft: Draft) => string) {
  const [start, setStart] = React.useState(first);
  const [draft, setDraft] = React.useState(first);
  // The form is drawn again after "Take theirs", so that fields that hold text of their own start again.
  const [round, setRound] = React.useState(0);
  const change = React.useMemo(() => ({
    set: (part: Partial<Draft>) => setDraft((d) => ({ ...d, ...part })),
    auth: (part: Partial<DraftAuth>) => setDraft((d) => ({ ...d, auth: { ...d.auth, ...part } })),
    config: (part: Partial<DraftConfig>) => setDraft((d) => ({ ...d, config: { ...d.config, ...part } })),
    imap: (part: Partial<DraftMailbox>) => setDraft((d) => ({ ...d, config: { ...d.config, imap: { ...d.config.imap, ...part } } })),
    postgres: (part: Partial<DraftDatabase>) => setDraft((d) => ({ ...d, config: { ...d.config, postgres: { ...d.config.postgres, ...part } } })),
  }), []);
  const take = (theirs: Draft) => {
    setStart(theirs);
    setDraft(theirs);
    setRound((n) => n + 1);
  };
  return { start, draft, round, take, change, changes: changedLabels(start, draft, secret(draft)) };
}

export type SourceDraft = ReturnType<typeof useSourceDraft>;
