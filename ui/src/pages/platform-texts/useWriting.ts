import { useEffect, useState } from "react";

import { useSaveText } from "@/api/admin/hooks/platformText";
import { useReadText, type PlatformText, type TextName } from "@/api/admin/hooks/texts";
import { changedSince } from "@/api/changes";
import { whyNot } from "@/lib/discussion";
import { dropDraft, keepDraft, readDraft } from "@/lib/drafts";
import { useUnsavedChangesGuard } from "@/lib/navigationGuard";
import { toast } from "@/lib/toast";
import { bytesOf } from "./words";

const JUST_READ = 2000;
const SAVED = "Text saved. Assistants use it from their next conversation.";
const SAVED_EMPTY = "Text saved. Assistants no longer receive a text from you.";

/** What undoing a change writes, undefined for the original. */
const before = ({ origin, value }: PlatformText) => (origin === "portal" ? value : undefined);

/** One of the two texts while it is written: what is typed, what it is based on, and saving it. */
export function useWriting(name: TextName, text: PlatformText) {
  const draftKey = `platform-text:${name}`;
  const [typed, setTyped] = useState<string | null>(null);
  const [based, setBased] = useState(text);
  const [clash, setClash] = useState<{ by?: string } | null>(null);
  const [failed, setFailed] = useState("");
  const [found, setFound] = useState(() => {
    const kept = text.editable ? readDraft<string>(draftKey) : null;
    return kept && kept.value !== text.value ? kept : null;
  });
  const save = useSaveText(text.key);
  const read = useReadText(name);
  // Saved by somebody else, or by Undo, while nothing is typed here: the page shows what is stored.
  if (typed === null && based !== text) setBased(text);

  const value = typed ?? based.value;
  const dirty = value !== based.value;
  useUnsavedChangesGuard(dirty);
  useEffect(() => {
    if (dirty) keepDraft(draftKey, value);
  }, [dirty, draftKey, value]);
  // What is typed is the same as what is stored again, so nothing of it waits any more.
  const settle = (to: string | null = null) => {
    if (to === null) dropDraft(draftKey);
    setTyped(to);
    setClash(null);
    setFailed("");
  };
  const caught = async (error: unknown) => {
    const first = changedSince(error);
    if (!first) return setFailed(whyNot(error));
    setBased(await read());
    setClash(first);
  };
  const over = bytesOf(value) - (text.max_bytes ?? Infinity);
  const waits = save.isPending || over > 0;

  /** Writes a text, or undefined for the original, over the one it is based on. */
  const write = async (next: string | undefined, said: string) => {
    if (save.isPending) return;
    setFailed("");
    try {
      const { version = based.version } = await save.mutateAsync({ value: next, now: before(based), version: based.version, said });
      // The save has read it again already.
      const now = await read(JUST_READ).catch((): PlatformText => ({ ...based, value: next ?? based.original, origin: next === undefined ? "file" : "portal", version }));
      setBased(now);
      dropDraft(draftKey);
      setClash(null);
      // What was typed while it was being saved is not saved yet.
      setTyped((typedNow) => (typedNow === null || typedNow === value ? null : typedNow));
    } catch (error) {
      await caught(error).catch((again: unknown) => setFailed(whyNot(again)));
    }
  };
  /** Changes what is in the field, with a way back. */
  const replace = (next: string | null, said: string) => {
    const was = value;
    settle(next);
    toast({ text: said, undo: () => setTyped(was) });
  };

  return {
    text: based, value, dirty, clash, failed, found, over, waits, write, replace,
    saving: save.isPending,
    change: setTyped,
    save: () => {
      if (!waits && (dirty || clash)) void write(value, value.trim() ? SAVED : SAVED_EMPTY);
    },
    goOn: () => {
      setTyped(found!.value);
      setFound(null);
    },
    leaveOut: () => {
      dropDraft(draftKey);
      setFound(null);
    },
  };
}

export type WritingState = ReturnType<typeof useWriting>;
