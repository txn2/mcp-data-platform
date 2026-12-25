import * as React from "react";

import { readSaved, useSaveConnection, type SavedConnection } from "@/api/admin/hooks/connectionEditor";
import type { ConnectionKind, OneConnection } from "@/api/admin/hooks/connectionList";
import { useSavedFirst } from "@/components/patterns/SavedFirst";
import { HIDDEN, sayValue } from "../settingNames";
import { changedNames, tidied, type Draft, type Words } from "./useDraft";
import { asText, secretsNamed, type Headers } from "./config";
import { elsewhere } from "./elsewhere";
import { askedAgain, sayRefusal, type Refusal } from "./refusal";

export interface Saved extends SavedConnection {
  /** Someone has to sign in before it can be used. */
  unsigned: boolean;
  /** Puts the earlier settings back. Missing where a secret is gone, or a value was over its limit. */
  undo?: () => Promise<unknown>;
}

const flat = (value: unknown): unknown[] => (value && typeof value === "object" ? Object.values(value).flatMap(flat) : [value]);

/** A secret that was replaced or taken out cannot be put back. */
const keepsSecrets = (was: Draft["start"], now: Draft["config"]) =>
  Object.entries(was).every(([k, v]) => !flat(v).includes(HIDDEN) || asText(v) === asText(now[k] as Headers));

/** A value over its limit is only saved again while it is the saved one. */
const keepsOver = (c: OneConnection, was: Draft["start"], now: Draft["config"]) => (c.over_limit ?? []).every(({ key }) => asText(was[key]) === asText(now[key]));

/** The earlier settings can be the less protected ones, and a stored secret does not go back to them by itself. */
const goesBack = (was: Draft["start"], now: Draft["config"]) => !flat(was).includes(HIDDEN) || !elsewhere(now, was);

const canUndo = (c: OneConnection | undefined, { moved, start, config }: Draft) => c !== undefined && !moved && goesBack(start, config) && keepsSecrets(start, config) && keepsOver(c, start, config);

const neverSignedIn = (c?: OneConnection) => !c?.sign_in || c.sign_in.state === "never";

/** Saving the editor: what goes there, what is refused, and somebody who saved first. */
export function useSaving({ kind, words, draft, connection, onAsk }: { kind: ConnectionKind; words: Words; draft: Draft; connection?: OneConnection; onAsk: (paths: string[], sent: Draft["config"]) => void }) {
  const save = useSaveConnection();
  const [refused, setRefused] = React.useState<Refusal | null>(null);
  const [saved, setSaved] = React.useState<Saved | null>(null);
  const [first] = React.useState(() => ({ version: connection?.version ?? "", config: draft.start, description: words.description }));
  const { name } = words;
  const saving = useSavedFirst({
    start: first,
    read: async () => { const now = await readSaved({ kind, name }); return { ...now, config: tidied(kind, now.config) }; },
    differ: (was, theirs) => [
      ...(was.description === theirs.description ? [] : [{ label: "Description", theirs: theirs.description || "None" }]),
      ...Object.keys({ ...was.config, ...theirs.config }).filter((k) => asText(was.config[k]) !== asText(theirs.config[k])).map((k) => ({ label: changedNames(kind, { [k]: 0 }, {})[0] ?? k, theirs: theirs.config[k] === HIDDEN ? "Another value, not shown" : sayValue(k, theirs.config[k]) || "Taken out" })),
    ],
    onTheirs: draft.take,
  });
  const send = async (then?: () => void) => {
    setRefused(null);
    const secrets = secretsNamed(draft.config);
    try {
      const answer = await save.mutateAsync({ kind, name, config: draft.config, description: words.description.trim(), secrets, version: connection && saving.based.version });
      const undo = canUndo(connection, draft)
        ? () => save.mutateAsync({ kind, name, config: draft.start, description: first.description, secrets: secretsNamed(draft.start), version: answer.version ?? "" })
        : undefined;
      setSaved({ ...answer, unsigned: draft.way === "person" && (draft.moved || neverSignedIn(connection)), undo });
      then?.();
    } catch (error) {
      if (await saving.caught(error).catch(() => false)) return;
      onAsk(askedAgain(error), draft.config);
      setRefused(sayRefusal(kind, error));
    }
  };
  return { send: (then?: () => void) => void send(then), busy: save.isPending, refused, saved, clash: saving.note };
}
