import { lazy, Suspense, useEffect, useRef, useState, type ReactNode } from "react";
import { Copy } from "lucide-react";

import { changedSince } from "@/api/changes";
import { useName } from "@/api/portal/hooks/names";
import type { NewPicture } from "@/components/MarkdownEditor";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { CompareText } from "@/components/ui/compare";
import { Form } from "@/components/ui/form";
import { Loading, Note } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { dropDraft, keepDraft, readDraft } from "@/lib/drafts";
import { askToLeave, useUnsavedChangesGuard } from "@/lib/navigationGuard";
import { showNumber } from "@/lib/quantity";
import { useCopy } from "@/lib/useCopy";
import { messageOf } from "./sending";

const MarkdownEditor = lazy(() => import("@/components/MarkdownEditor").then((m) => ({ default: m.MarkdownEditor })));

/** A text and what belongs to it, and the versions a save of it goes with. */
export interface Based<V> {
  value: V;
  versions: Record<string, string>;
}

export interface WritingProps<V extends { text: string }> {
  /** "Edit “receipts”", "New note" */
  title: ReactNode;
  /** The page around it says the title already, so it is only read out here. */
  quiet?: boolean;
  /** What the text is: "What it holds". */
  label: string;
  /** "description", in "saved this description while you were writing". */
  word: string;
  /** Who can read it. */
  who: string;
  /** What this text is kept under in the browser until it is saved. */
  draftKey: string;
  /** What is saved now. */
  start: Based<V>;
  /** What was typed elsewhere on the page, and goes on here. */
  typed?: V;
  /** There is nothing to save it over yet. */
  fresh?: boolean;
  max: number;
  /** Saves it over what it was based on. It throws when that did not work. */
  onSend: (value: V, based: Based<V>) => Promise<void>;
  /** Reads what somebody else saved meanwhile. */
  onRead?: () => Promise<Based<V>>;
  /** Given a refusal first. True when the page around it asks what to do. */
  onRefused?: (error: unknown, value: V) => boolean;
  onDone: () => void;
  /** What the button says: "Save". */
  save?: string;
  /** What to do when writing is not allowed any more. */
  refused: string;
  /** Fields above the text, and below it. */
  before?: (value: V, change: (part: Partial<V>) => void) => ReactNode;
  after?: (value: V, change: (part: Partial<V>) => void) => ReactNode;
  /** Something about this text as it is now, right under it. */
  under?: (value: V) => ReactNode;
  /** In place of the button, such as while something else is asked. */
  asks?: ReactNode;
  /** Asks for a picture to put in the text. Without it there is no Picture button. */
  onPicture?: () => Promise<NewPicture | null>;
  /** The value as text, for the comparison with what somebody else saved. */
  read?: (value: V) => string;
}

const REFUSED = 403;
const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);

export interface Clash<V> {
  by?: string;
  theirs: Based<V>;
}

/** What went wrong with the last save. */
type Failure = { why: string; refused: boolean } | null;

/** What is typed, kept in this browser until it is saved, and what became of the last save. */
export function useWriting<V extends { text: string }>({ draftKey, start, typed, fresh, max, onSend, onRead, onRefused, onDone }: Pick<WritingProps<V>, "draftKey" | "start" | "typed" | "fresh" | "max" | "onSend" | "onRead" | "onRefused" | "onDone">) {
  const [based, setBased] = useState(start);
  const [value, setValue] = useState(typed ?? start.value);
  const [found, setFound] = useState(() => {
    const draft = readDraft<V>(draftKey);
    return draft && !same(draft.value, start.value) && !same(draft.value, typed) ? draft : null;
  });
  const [clash, setClash] = useState<Clash<V> | null>(null);
  const [failure, setFailure] = useState<Failure>(null);
  const [busy, setBusy] = useState(false);
  const dirty = !same(value, based.value);
  const release = useUnsavedChangesGuard(dirty);
  useEffect(() => {
    if (dirty) keepDraft(draftKey, value);
  }, [dirty, draftKey, value]);
  const leave = () => {
    dropDraft(draftKey);
    // What follows may open another page, and nothing is left to lose here.
    release();
    onDone();
  };
  const refusedBy = async (error: unknown) => {
    if (onRefused?.(error, value)) return;
    const since = onRead && changedSince(error);
    if (!since) return setFailure({ why: messageOf(error), refused: (error as { status?: number }).status === REFUSED });
    setClash({ by: since.by, theirs: await onRead() });
  };
  const save = async (over = based) => {
    if (busy || [...value.text].length > max) return;
    if (!dirty && !fresh && over === based) return leave();
    setBusy(true);
    setFailure(null);
    // Whoever saves this text has left the one from before.
    setFound(null);
    try {
      await onSend(value, over);
      leave();
    } catch (error) {
      await refusedBy(error).catch((again: unknown) => setFailure({ why: messageOf(again), refused: false }));
    } finally {
      setBusy(false);
    }
  };
  return {
    value, based, found, clash, failure, busy, dirty, save,
    change: (part: Partial<V>) => setValue((v) => ({ ...v, ...part })),
    cancel: () => askToLeave(leave),
    goOn: () => {
      setValue(found!.value);
      setFound(null);
    },
    leaveOut: () => {
      dropDraft(draftKey);
      setFound(null);
    },
    take: (theirs: Based<V>) => {
      setBased(theirs);
      setValue(theirs.value);
      setClash(null);
    },
    mine: (theirs: Based<V>) => {
      setBased(theirs);
      setClash(null);
      void save(theirs);
    },
  };
}

type State<V extends { text: string }> = ReturnType<typeof useWriting<V>>;

/** What was written here before and is still in this browser. */
export function FromBefore({ found, goOn, leaveOut }: { found: { at: string } | null; goOn: () => void; leaveOut: () => void }) {
  if (!found) return null;
  return (
    <Note title={<>You were writing this <When at={found.at} /></>}>
      <p>It was not saved. It is still in this browser.</p>
      <div className="mt-1.5 flex flex-wrap gap-2">
        <Button type="button" variant="outline" onClick={goOn}>Go on with it</Button>
        <Button type="button" variant="outline" onClick={leaveOut}>Leave it out</Button>
      </div>
    </Note>
  );
}

/** Somebody else saved first: the difference, and whose text goes on. */
export function SavedFirst<V>({ state: { clash, value, take, mine }, word, read }: { state: { clash: Clash<V> | null; value: V; take: (theirs: Based<V>) => void; mine: (theirs: Based<V>) => void }; word: string; read: (value: V) => string }) {
  const [compare, setCompare] = useState(false);
  const name = useName(clash?.by) ?? clash?.by ?? "Somebody";
  if (!clash) return null;
  return (
    <div role="alert">
      <Note tone="warn" title={<><bdi>{name}</bdi> saved this {word} while you were writing.</>}>
        <p>Yours is not saved yet. “Save mine” takes their change out again, unless you add it to yours first.</p>
        {compare && <div className="my-2 rounded-md border bg-card p-3"><CompareText label="From theirs to yours" before={read(clash.theirs.value)} after={read(value)} /></div>}
        <div className="mt-1.5 flex flex-wrap gap-2">
          <Button type="button" variant="outline" aria-expanded={compare} onClick={() => setCompare(!compare)}>{compare ? "Hide the difference" : "Show the difference"}</Button>
          <Button type="button" variant="outline" onClick={() => mine(clash.theirs)}>Save mine</Button>
          <Button type="button" variant="outline" onClick={() => take(clash.theirs)}>Take theirs</Button>
        </div>
      </Note>
    </div>
  );
}

function CopyText({ text }: { text: string }) {
  const { copied, copy } = useCopy();
  return <Button type="button" variant="outline" onClick={() => copy(text)}><Copy aria-hidden />{copied === "yes" ? "Copied" : "Copy the text"}</Button>;
}

function NotSaved({ failure, refused }: { failure: Failure; refused: string }) {
  if (!failure) return null;
  return <Note tone="error" title="It was not saved">{failure.refused ? refused : <>{failure.why} Everything you wrote is still here.</>}</Note>;
}

function sayState({ busy, dirty }: { busy: boolean; dirty: boolean }, fresh?: boolean) {
  if (busy) return "";
  if (dirty) return "Not saved yet. A copy stays in this browser";
  return fresh ? "Not written yet" : "Nothing changed yet";
}

/** Not while something is asked first, and not where the answer would be no again. */
const canSave = <V extends { text: string }>({ clash, failure }: State<V>, { asks }: WritingProps<V>) => !clash && !failure?.refused && !asks;

/** The buttons, which stay in view under a long text. */
function Foot<V extends { text: string }>({ state, props }: { state: State<V>; props: WritingProps<V> }) {
  const { failure, busy, value } = state;
  const over = [...value.text].length - props.max;
  return (
    <div className="sticky -bottom-3 z-10 sm:-bottom-6 -mx-3.5 -mb-3 grid gap-2 rounded-b-md border-t bg-card px-3.5 py-2.5">
      <NotSaved failure={failure} refused={props.refused} />
      {over > 0 && <p role="alert" className="text-destructive">The text is {showNumber(over)} characters too long. Take some out, then save it.</p>}
      {props.asks}
      <div className="flex flex-wrap items-center gap-2">
        {canSave(state, props) && <Button type="submit" busy={busy && "Saving…"}>{failure ? "Try again" : (props.save ?? "Save")}</Button>}
        {failure?.refused && <CopyText text={value.text} />}
        <Button type="button" variant="outline" onClick={state.cancel}>Cancel</Button>
        <span role="status" className="text-muted-foreground max-md:text-xs">{sayState(state, props.fresh)}</span>
      </div>
    </div>
  );
}

/**
 * Where a longer text is written: a description, a note, a definition or a
 * page. What is typed stays in this browser until it is saved, and somebody
 * else's change is never written over without a question.
 */
export function Writing<V extends { text: string }>(props: WritingProps<V>) {
  const { title, quiet, label, who, max, before, after, under } = props;
  const state = useWriting(props);
  const { value, clash, busy, change, save } = state;
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    // On a page of its own the reader is at its top already.
    if (quiet) return;
    box.current?.querySelector("h2")?.focus();
    box.current?.scrollIntoView?.({ block: "start" });
  }, [quiet]);
  const submit = () => {
    if (!clash && !props.asks) void save();
  };
  return (
    <Card ref={box} role="region" aria-label="Write" className="gap-0 px-3.5 py-3">
      <Form className="gap-3" onSubmit={submit}>
        <h2 tabIndex={-1} className={quiet ? "sr-only" : "font-semibold wrap-anywhere outline-none"}>{title}</h2>
        <FromBefore {...state} />
        <SavedFirst state={state} word={props.word} read={props.read ?? ((v) => v.text)} />
        {before?.(value, change)}
        <div className="grid grid-cols-[minmax(0,1fr)] gap-1">
          <span className="font-medium">{label}</span>
          <Suspense fallback={<Loading label="Loading the editor" />}>
            <MarkdownEditor label={label} value={value.text} onChange={(text) => change({ text } as Partial<V>)} max={max} busy={busy} onSave={submit} onPicture={props.onPicture} minHeight="240px" />
          </Suspense>
          {under?.(value)}
        </div>
        {after?.(value, change)}
        <p className="text-muted-foreground">{who}</p>
        <Foot state={state} props={props} />
      </Form>
    </Card>
  );
}
