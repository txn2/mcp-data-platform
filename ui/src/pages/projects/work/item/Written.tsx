import { lazy, Suspense, useEffect, useRef, useState } from "react";
import { Pencil } from "lucide-react";

import { changedSince, toastWithUndo } from "@/api/changes";
import { patchWork, readWork, useChangeWork, useWorkRefresh, type Epic, type WorkItem } from "@/api/portal/hooks/work";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { CompareText } from "@/components/ui/compare";
import { Form } from "@/components/ui/form";
import { Loading, Note } from "@/components/ui/say";
import { TextField } from "@/components/ui/text-field";
import { askToLeave, useUnsavedChangesGuard } from "@/lib/navigationGuard";
import { MarkdownRenderer } from "@/components/renderers/MarkdownRenderer";
import { usePressedTasks } from "@/lib/tasks";
import { toast } from "@/lib/toast";
import { usePicture } from "../../knowledge/PictureSheet";
import { useSayName } from "../usePeople";
import { TEXT_MAX, TITLE_MAX, whyRefused } from "../workWords";

const MarkdownEditor = lazy(() => import("@/components/MarkdownEditor").then((m) => ({ default: m.MarkdownEditor })));

/** Longer texts are folded, so that what people say about it stays near. */
const LONG = 1_400;

type Thing = WorkItem | Epic;

/** What the item or epic is about, read and written in one place. */
export function Written({ thing, can, editing, onEditing, onNavigate }: { thing: Thing; can: boolean; editing: boolean; onEditing: (on: boolean) => void; onNavigate: (path: string) => void }) {
  const { text, version, saving, press } = useTasksOf(thing);
  // Writing starts from the text with its tasks as they were pressed, so it waits until those are saved.
  if (editing && !saving) return <Writing thing={{ ...thing, text, version }} onDone={() => onEditing(false)} />;
  const edit = (label: string, look: "ghost" | "outline") => can && <Button type="button" variant={look} className="self-start justify-self-start" data-focus="edit" onClick={() => onEditing(true)}><Pencil aria-hidden />{label}</Button>;
  return (
    <Card role="region" aria-label="Description" className="gap-1.5 px-3.5 py-3">
      <div className="flex min-h-control items-center gap-2">
        <h3 className="font-semibold">Description</h3>
        {text && edit("Edit", "ghost")}
      </div>
      {text
        ? <Reading text={text} onTask={can ? press : undefined} onNavigate={onNavigate} />
        : <><p className="text-muted-foreground">No description yet.</p>{edit("Add description", "outline")}</>}
    </Card>
  );
}

/** The description, and pressing its tasks. */
function useTasksOf(thing: Thing) {
  const change = useChangeWork();
  const refresh = useWorkRefresh();
  const sayName = useSayName();
  const why = (e: unknown) => {
    const since = changedSince(e);
    if (!since) return whyRefused(e, sayName);
    void refresh(thing.project);
    return `${since.by ? sayName(since.by, thing.project) : "Someone"} changed this since you opened it. Try again.`;
  };
  const save = (text: string, version: number) => change.mutateAsync({ project: thing.project, ref: thing.id, patch: { text, base_version: version } }).then(thingOf).then(savedOf);
  return usePressedTasks(savedOf(thing), save, (e) => toast({ text: `The task was not changed: ${why(e)}` }));
}

const savedOf = (t: Thing) => ({ text: t.text ?? "", version: t.version });

function Reading({ text, onTask, onNavigate }: { text: string; onTask?: (at: number, on: boolean) => void; onNavigate: (path: string) => void }) {
  const [all, setAll] = useState(false);
  const long = text.length > LONG;
  const cut = long && !all;
  return (
    <>
      <div className={cut ? "relative max-h-80 overflow-hidden mask-b-from-70%" : ""} inert={cut}><MarkdownRenderer content={text} bare asks onNavigate={onNavigate} onTask={onTask} /></div>
      {long && <Button type="button" variant="link" className="-ml-1 self-start justify-self-start px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show less" : "Show more"}</Button>}
    </>
  );
}

interface Clash {
  by: string;
  theirs: Thing;
}

interface Text {
  title: string;
  text: string;
}
const textOf = (t: Thing): Text => ({ title: t.title, text: t.text ?? "" });

/** What of it is new against what it was written over. */
const newIn = (now: Text, was: Text) => ({ ...(now.title !== was.title && { title: now.title }), ...(now.text !== was.text && { text: now.text }) });

/** Saves a title and a text, and holds what somebody else saved first. */
function useWriting(thing: Thing, onDone: () => void) {
  const [based, setBased] = useState(thing);
  const [clash, setClash] = useState<Clash | null>(null);
  const [failure, setFailure] = useState("");
  const change = useChangeWork();
  const refresh = useWorkRefresh();
  const sayName = useSayName();
  const refused = (e: Error) => {
    const since = changedSince(e);
    if (!since) return setFailure(whyRefused(e, sayName));
    const by = since.by ? sayName(since.by, thing.project) : "Someone";
    void refetch(thing).then((theirs) => setClash({ by, theirs }), () => setFailure("Someone else changed this, and the latest version could not be loaded."));
  };
  const save = (now: Text, over: Thing = based) => {
    const from = textOf(over);
    const said = newIn(now, from);
    if (over === based && Object.keys(said).length === 0) return onDone();
    setFailure("");
    change.mutate({ project: thing.project, ref: thing.id, patch: { ...said, base_version: over.version } }, {
      onSuccess: (view) => {
        onDone();
        toastWithUndo("Saved", () => patchWork(thing.project, thing.id, { ...from, base_version: thingOf(view).version }), () => void refresh(thing.project));
      },
      onError: refused,
    });
  };
  const take = (theirs: Thing) => { setBased(theirs); setClash(null); };
  return { based: textOf(based), clash, failure, busy: change.isPending, save, take };
}

function Writing({ thing, onDone }: { thing: Thing; onDone: () => void }) {
  const [title, setTitle] = useState(thing.title);
  const [text, setText] = useState(thing.text ?? "");
  const { based, clash, failure, busy, save, take } = useWriting(thing, onDone);
  const picture = usePicture(thing.project);
  const box = useRef<HTMLDivElement>(null);
  const trouble = useRef<HTMLDivElement>(null);
  const now = { title: title.trim(), text };
  useUnsavedChangesGuard(Object.keys(newIn(now, based)).length > 0);
  useEffect(() => { box.current?.querySelector<HTMLElement>("input")?.focus(); }, []);
  // On a phone Save is far below where it is said.
  useEffect(() => { if (clash || failure) trouble.current?.scrollIntoView({ block: "center" }); }, [clash, failure]);

  const send = (over?: Thing) => { if (now.title && text.length <= TEXT_MAX && !busy) save(now, over); };
  const takeTheirs = (theirs: Thing) => {
    take(theirs);
    setTitle(theirs.title);
    setText(theirs.text ?? "");
  };
  return (
    <Card ref={box} role="region" aria-label="Edit" className="gap-3 px-3.5 py-3">
      <Form className="grid grid-cols-[minmax(0,1fr)] gap-3" onSubmit={() => { if (!clash) send(); }}>
        {(clash || failure) && (
          <div ref={trouble} className="grid grid-cols-[minmax(0,1fr)] gap-3">
            {clash && <ClashNote clash={clash} based={based} mine={{ title, text }} busy={busy} onMine={() => send(clash.theirs)} onTheirs={() => takeTheirs(clash.theirs)} />}
            {failure && <Note tone="error" title="Your changes could not be saved">{failure} Your text is kept.</Note>}
          </div>
        )}
        <TextField label="Title" required missing="Enter a title." max={TITLE_MAX} value={title} onChange={setTitle} />
        <div className="grid grid-cols-[minmax(0,1fr)] gap-1">
          <span className="font-medium">Description</span>
          <Suspense fallback={<Loading label="Loading the editor" />}>
            <MarkdownEditor label="Description" value={text} onChange={setText} max={TEXT_MAX} saved={based.text} busy={busy} onSave={() => send()} onPicture={picture.ask} asks minHeight="240px" />
          </Suspense>
        </div>
        <div className="flex flex-wrap gap-2">
          {!clash && <Button type="submit" busy={busy && "Saving…"}>{failure ? "Try again" : "Save"}</Button>}
          <Button type="button" variant="outline" onClick={() => askToLeave(onDone)}>Cancel</Button>
        </div>
      </Form>
      {picture.sheet}
    </Card>
  );
}

/** Somebody else saved while the reader was writing: both texts are kept until one is chosen. */
function ClashNote({ clash: { by, theirs }, based, mine, busy, onMine, onTheirs }: { clash: Clash; based: Text; mine: Text; busy: boolean; onMine: () => void; onTheirs: () => void }) {
  const [compare, setCompare] = useState(false);
  const both = (t: Text) => `${t.title}\n\n${t.text}`;
  return (
    <Note tone="warn" title={`${by} changed ${theirs.title === based.title ? "the description" : "this"} while you were editing.`}>
      <p role="alert">Your version has not been saved. “Overwrite” replaces their change with your version.</p>
      {compare && <div className="my-2 rounded-md border bg-card p-3"><CompareText label="Differences between their version and yours" before={both(textOf(theirs))} after={both(mine)} /></div>}
      <div className="mt-1.5 flex flex-wrap gap-2">
        <Button type="button" variant="outline" aria-expanded={compare} onClick={() => setCompare(!compare)}>{compare ? "Hide differences" : "Show differences"}</Button>
        <Button type="button" variant="outline" busy={busy && "Saving…"} onClick={onMine}>Overwrite</Button>
        <Button type="button" variant="outline" onClick={onTheirs}>Use their version</Button>
      </div>
    </Note>
  );
}

const thingOf = (v: { work_item?: WorkItem; epic?: Epic }): Thing => (v.work_item ?? v.epic)!;
const refetch = (t: Thing) => readWork(t.project, t.id).then(thingOf);
