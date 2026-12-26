import * as React from "react";

import { readPersonaPage, useSavePersona, type PersonaPage, type PersonaParts } from "@/api/admin/hooks/personaPages";
import { useSavedFirst, type Difference } from "@/components/patterns/SavedFirst";
import { asSentence } from "@/components/patterns/CodeText";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { useUnsavedChangesGuard } from "@/lib/navigationGuard";
import { toast } from "@/lib/toast";
import { useLatest } from "@/lib/useLatest";
import { sayCount } from "@/lib/values";
import { useFirstPeople } from "./WhoLoses";
import { forPeople } from "./words";

const FIRST = 12;

interface PartDraft<T> {
  p: PersonaPage;
  /** What the tab changes, as it is stored. */
  read: (p: PersonaPage) => T;
  same: (a: T, b: T) => boolean;
  parts: (value: T) => PersonaParts;
  said: string;
  differ: (was: PersonaPage, theirs: PersonaPage) => Difference[];
}

/** One part of a persona that is changed on the page itself and saved with the bar under it. */
export function usePartDraft<T>({ p, read, same, parts, said, differ }: PartDraft<T>) {
  const [draft, setDraft] = React.useState<T | null>(null);
  const save = useSavePersona(p.name);
  const first = useSavedFirst({ start: p, read: () => readPersonaPage(p.name), differ, onTheirs: () => setDraft(null) });
  // Saved elsewhere, or by Undo, while nothing was changed here: the page shows what is stored.
  if (draft === null && p !== first.based && !first.note) first.rebase(p);
  const base = read(first.based);
  const value = draft ?? base;
  const dirty = draft !== null && !same(draft, base);
  const release = useUnsavedChangesGuard(dirty);
  const send = () => {
    if (!dirty || save.isPending || first.note) return;
    save.mutate(
      { parts: parts(value), version: first.based.version, said: () => said },
      {
        onSuccess: (now) => {
          release();
          first.rebase(now);
          setDraft(null);
        },
        onError: (e) => void first.caught(e).then((clash) => clash && save.reset()),
      },
    );
  };
  const discard = () => {
    const was = draft;
    save.reset();
    setDraft(null);
    toast({ text: "Changes discarded", undo: () => setDraft(was) });
  };
  return { value, base, set: (next: T) => setDraft(next), dirty, send, discard, saving: save.isPending, failed: save.error?.message, clash: first.note };
}

/** "3 tools added", with their names. */
export interface Changed {
  id: string;
  text: string;
  names: string[];
}

interface SaveBarProps {
  draft: Omit<ReturnType<typeof usePartDraft<unknown>>, "value" | "base" | "set">;
  p: PersonaPage;
  /** What is different for its people. Empty: nothing is, today. */
  changes: Changed[];
  /** Said when nothing is different for anybody. */
  none: string;
  /** "The rules could not be saved" */
  failed: string;
}

/** What a save would change and for how many people, and Save, always in view while something is changed. */
export function SaveBar({ draft, p, changes, none, failed }: SaveBarProps) {
  const [open, setOpen] = React.useState(false);
  const id = React.useId();
  useSaveKey(draft.dirty, draft.send);
  if (![draft.dirty, draft.saving, draft.clash].some(Boolean)) return null;
  const shown = open && changes.length > 0;
  return (
    <div data-slot="save-bar" role="region" aria-label="Unsaved changes" className="sticky -bottom-3 z-10 -mx-3 grid grid-cols-[minmax(0,1fr)] gap-2 border-t bg-background px-3 py-2.5 sm:-bottom-6">
      {draft.clash ?? (draft.failed && <Note tone="error" title={`${failed}.`}>{asSentence(draft.failed)} Your changes are not lost. Try again.</Note>)}
      {shown && <Named id={id} changes={changes} />}
      <div className="flex flex-wrap items-center gap-2">
        <Buttons draft={draft} />
        <Says changes={changes} p={p} none={none} />
        {changes.length > 0 && <Button type="button" variant="link" aria-expanded={open} aria-controls={shown ? id : undefined} onClick={() => setOpen(!open)}>{open ? "Hide changes" : "Show changes"}</Button>}
      </div>
    </div>
  );
}

function Buttons({ draft }: Pick<SaveBarProps, "draft">) {
  return (
    <>
      <Button type="button" busy={draft.saving && "Saving…"} reason={draft.clash ? "Choose which values to keep first." : undefined} onClick={draft.send}>{draft.failed ? "Try again" : "Save"}</Button>
      <Button type="button" variant="outline" disabled={draft.saving} onClick={draft.discard}>Discard changes</Button>
    </>
  );
}

/** Cmd+S or Ctrl+S saves while there is something to save. */
function useSaveKey(dirty: boolean, onSave: () => void) {
  const send = useLatest(onSave);
  React.useEffect(() => {
    if (!dirty) return undefined;
    const key = (e: KeyboardEvent) => {
      if (!(e.metaKey || e.ctrlKey) || e.key !== "s") return;
      e.preventDefault();
      send.current();
    };
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  }, [dirty, send]);
}

/** "Not saved yet: 3 tools added for Dana Reyes, Sam Ortiz, Ben Both and 2 more" */
function Says({ changes, p, none }: Pick<SaveBarProps, "changes" | "p" | "none">) {
  const names = useFirstPeople(p);
  const whom = p.for === "program" ? "for the program" : forPeople(p, names);
  return <p role="status" className="min-w-0 wrap-anywhere">{changes.length === 0 ? `Not saved yet. ${none}` : `Not saved yet: ${changes.map((c) => c.text).join(", ")} ${whom}`.trim()}</p>;
}

function Named({ id, changes }: { id: string; changes: Changed[] }) {
  return (
    <ul id={id} tabIndex={0} aria-label="Changes" className="max-h-48 overflow-y-auto rounded-md border bg-card px-3 py-1">
      {changes.map((c) => (
        <li key={c.id} className="border-b py-1.5 wrap-anywhere last:border-b-0">
          <span className="font-semibold">{c.text}</span>
          {c.names.length > 0 && <span className="block text-muted-foreground">{c.names.slice(0, FIRST).join(", ")}{c.names.length > FIRST && ` and ${sayCount(c.names.length - FIRST)} more`}</span>}
        </li>
      ))}
    </ul>
  );
}
