import * as React from "react";

import type { SourceKind } from "@/api/admin/hooks/webhookList";
import type { WebhookSource } from "@/api/admin/types";
import type { Draft, DraftAuth, DraftConfig, DraftDatabase, DraftMailbox } from "./draft";
import type { Example } from "./example";

/** What every part of the source editor works with. */
export interface SourceEditor {
  kind: SourceKind;
  isNew: boolean;
  /** Missing while a source is added. */
  saved?: WebhookSource;
  start: Draft;
  draft: Draft;
  /** Each changes some of the settings. */
  set: (part: Partial<Draft>) => void;
  auth: (part: Partial<DraftAuth>) => void;
  config: (part: Partial<DraftConfig>) => void;
  imap: (part: Partial<DraftMailbox>) => void;
  postgres: (part: Partial<DraftDatabase>) => void;
  /** What the pasted request, or an event of the database, holds. */
  example: Example | null;
}

export const SourceEditorContext = React.createContext<SourceEditor | null>(null);

export function useSourceEditor(): SourceEditor {
  const editor = React.useContext(SourceEditorContext);
  if (!editor) throw new Error("useSourceEditor is used outside a source editor");
  return editor;
}
