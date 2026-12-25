import * as React from "react";

import { useEditorFacts, type Config } from "@/api/admin/hooks/connectionEditor";
import type { ConnectionKind, OneConnection } from "@/api/admin/hooks/connectionList";
import type { OpenField } from "@/components/ui/form";
import { useUnsavedChangesGuard } from "@/lib/navigationGuard";
import { useSaveKey } from "@/lib/useSaveKey";
import { useSignIn } from "../signIn";
import type { Editor } from "./context";
import { tidyName } from "./names";
import { useAgain } from "./useAgain";
import { useCheck } from "./useCheck";
import { useDraft, type Words } from "./useDraft";
import { useSaving } from "./useSaving";

export interface EditorInput {
  kind: ConnectionKind;
  /** Missing while a connection is added. */
  connection?: OneConnection;
  saved: Config;
  words: Words;
  onWords: (words: Words) => void;
}

/** Everything the editor of one connection holds: what is typed, the check, the save and the sign-in after it. */
export function useEditorState({ kind, connection, saved, words, onWords }: EditorInput) {
  const isNew = !connection;
  const draft = useDraft({ kind, saved, isNew, words, onWords });
  const named = React.useMemo(() => ({ ...words, name: isNew ? tidyName(words.name) : words.name }), [isNew, words]);
  const { name } = named;
  const { again, onAsk } = useAgain(draft);
  const check = useCheck({ kind, name, config: draft.config, onAsk });
  const saving = useSaving({ kind, words: named, draft, connection, onAsk });
  const signIn = useSignIn(React.useMemo(() => ({ kind, name }), [kind, name]));
  const { data: facts } = useEditorFacts();
  const [open, setOpen] = React.useState<OpenField[]>([]);
  const page = React.useRef<HTMLDivElement>(null);
  /** Whether the person asked to sign in right after saving. */
  const signsIn = React.useRef(false);
  const dirty = draft.changes.length > 0 || (isNew && words.name !== "");
  useUnsavedChangesGuard(dirty && !saving.saved);

  const saveFirst = (then: boolean) => () => { signsIn.current = then; };
  const send = () => { if (!saving.busy) saving.send(signsIn.current ? signIn.start : undefined); };
  useSaveKey(() => {
    if (!dirty || saving.busy) return;
    signsIn.current = false;
    page.current?.querySelector("form")?.requestSubmit();
  });
  const { start, config, set, replace, moved, way, setWay } = draft;
  const editor: Editor = { kind, name, connection, start, config, set, replace, moved, again, way, setWay, names: check.names, check: check.run, servers: facts?.servers ?? 0, redirectUrl: facts?.redirect_url ?? "" };
  return { isNew, name, editor, draft, check, saving, signIn, open, setOpen, page, dirty, saveFirst, send };
}
