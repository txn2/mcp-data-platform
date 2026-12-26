import { useEffect, useRef, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import { changedSince, toastWithUndo } from "@/api/changes";
import { checkCode, differencesOf, refusalsOf, saveCode, tryCode, tryForm, type Checked, type Difference, type Refusal, type SavedCode, type Tried, type TriedForm } from "@/api/automations/code";
import { again, one as keyOf } from "@/api/automations/keys";
import { useAutomationsChanged } from "@/api/automations/list";
import { fullQuery, type FullAutomation } from "@/api/automations/one";
import { restoreVersion } from "@/api/automations/versions";
import { sayCount } from "@/lib/values";
import type { One } from "../page/useOne";
import { dropCode, hasDraft, keepCode, readCode, type CodeDraft } from "./draft";

// Changing the code, and what became of the last check, try or save (#3406).

export type Work = "check" | "try" | "save";

/** What stands beside the code. */
export type Outcome =
  | { kind: "busy"; work: Work; writes?: boolean }
  | { kind: "refused"; refusals: Refusal[] }
  | { kind: "good"; checked: Checked; text: string }
  | { kind: "tried"; tried: Tried; writes: boolean }
  | { kind: "form"; tried: TriedForm; writes: boolean }
  | { kind: "failed"; work: Work; error: unknown }
  | { kind: "saved"; saved: SavedCode };

/** What has to be answered before a save goes on. */
export type Asked = ({ kind: "differs"; differences: Difference[] } | { kind: "rights" }) & { /** The version it is saved on top of. */ base: number };

/** The text as it stands: the saved one, or the one that somebody is changing. */
function useText({ id, writes, full }: One) {
  const { version } = full.contract;
  const [draft, setDraft] = useState<CodeDraft | null>(() => (writes ? readCode(id) : null));
  const [editing, setEditing] = useState(() => writes && hasDraft(id, full.source));
  const text = draft?.text ?? full.source;
  const dirty = text !== full.source;
  // Once it is the saved code, it is no draft any more, whatever the server makes of it later.
  useEffect(() => {
    if (draft && !dirty) setDraft(null);
  }, [draft, dirty]);
  return {
    text, dirty, editing, setEditing,
    /** The version the changes were made from. */
    from: draft?.version ?? version,
    newer: dirty && draft !== null && draft.version < version,
    write: (to: string) => {
      const next = to === full.source ? null : { text: to, version: draft?.version ?? version };
      if (next) keepCode(id, next);
      else dropCode(id);
      setDraft(next);
    },
    /** It was saved: the text stays in sight until it is there as the saved one. */
    kept: () => {
      dropCode(id);
      setEditing(false);
    },
    drop: () => {
      dropCode(id);
      setDraft(null);
      setEditing(false);
    },
  };
}

export function useCode(one: One) {
  const { id, row, full, nameOf } = one;
  const { version } = full.contract;
  const text = useText(one);
  const qc = useQueryClient();
  const changed = useAutomationsChanged();
  const [outcome, setOutcome] = useState<Outcome | null>(null);
  const [asked, setAsked] = useState<Asked | null>(null);
  const last = useRef(0);
  const saving = useMutation({ mutationFn: (sent: { base: number; summary?: string }) => saveCode(id, sent.base, { source: text.text, ...(sent.summary && { change_summary: sent.summary, user_agreed: true }) }) });

  /** Shows that something is going on, and then what came of it. An answer that nobody waits for any more is left out. */
  async function run(work: Work, act: () => Promise<Outcome | null>, writes?: boolean) {
    const turn = ++last.current;
    setOutcome({ kind: "busy", work, writes });
    const now = await act().catch((error: unknown): Outcome => {
      const refusals = refusalsOf(error);
      return refusals.length > 0 ? { kind: "refused", refusals } : { kind: "failed", work, error };
    });
    if (turn === last.current) setOutcome(now);
  }

  const taken = (saved: SavedCode, base: number): Outcome => {
    // It is the saved code from now on, before the server is asked again.
    qc.setQueryData<FullAutomation>(fullQuery(id).queryKey, (was) => was && { ...was, source: text.text, contract: { ...was.contract, version: saved.version } });
    text.kept();
    setAsked(null);
    changed();
    const back = () => restoreVersion(id, base, saved.version, { change_summary: `It is version ${base} again.`, user_agreed: true });
    toastWithUndo(`Version ${sayCount(saved.version)} is saved`, back, () => { setOutcome(null); changed(); });
    return { kind: "saved", saved };
  };

  async function send(base: number, summary?: string): Promise<Outcome | null> {
    try {
      return taken(await saving.mutateAsync({ base, summary }), base);
    } catch (error) {
      const differences = differencesOf(error);
      if (differences) {
        setAsked({ kind: "differs", differences, base });
        return null;
      }
      if (!changedSince(error)) throw error;
      // The version that somebody else saved is read, and the page asks which one it is to be.
      setAsked(null);
      await again(qc, keyOf(id));
      return null;
    }
  }

  /** Somebody else's automation runs with the rights of who saves it. It is said before, and the check says whether more has to be said. */
  async function sendForOther(base: number): Promise<Outcome | null> {
    const checked = await checkCode(id, text.text);
    if (!checked.ok) return { kind: "refused", refusals: checked.refusals ?? [] };
    setAsked(checked.differences?.length ? { kind: "differs", differences: checked.differences, base } : { kind: "rights", base });
    return null;
  }

  const other = !row.library && row.owner !== undefined && nameOf(row.owner) !== "You";
  const busy = outcome?.kind === "busy" || saving.isPending;
  return {
    ...text,
    outcome, asked, busy, other,
    saving: saving.isPending,
    saveError: saving.error,
    close: () => setOutcome(null),
    unask: () => { setAsked(null); saving.reset(); },
    check: () => run("check", async () => {
      const checked = await checkCode(id, text.text);
      return checked.ok ? { kind: "good", checked, text: text.text } : { kind: "refused", refusals: checked.refusals ?? [] };
    }),
    save: () => {
      if (!text.dirty || busy) return;
      void run("save", () => (other ? sendForOther(text.from) : send(text.from)));
    },
    /** After somebody else saved first: the changes become a version on top of theirs. */
    saveMine: () => void run("save", () => (other ? sendForOther(version) : send(version))),
    /** After the question was answered. It stays open while it is saved, and gives back why it could not be. */
    agree: async (summary?: string): Promise<unknown> => {
      try {
        const done = await send(asked!.base, summary);
        if (done) setOutcome(done);
        return null;
      } catch (error) {
        const refusals = refusalsOf(error);
        if (refusals.length === 0) return error;
        setAsked(null);
        setOutcome({ kind: "refused", refusals });
        return null;
      }
    },
    tryIt: (params: Record<string, unknown>, writes: boolean) => run("try", async () => ({ kind: "tried", writes, tried: await tryCode(id, { source: text.text, params, allow_writes: writes }) }), writes),
    tryForm: (values: Record<string, unknown>, writes: boolean) => run("try", async () => ({ kind: "form", writes, tried: await tryForm(id, { source: text.text, values, allow_writes: writes }) }), writes),
  };
}

export type Code = ReturnType<typeof useCode>;
