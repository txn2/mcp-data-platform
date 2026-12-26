import * as React from "react";
import { ArrowLeft, Download, FileCode, MessageSquare, Pencil, TriangleAlert } from "lucide-react";

import { ConfirmDialog } from "@/components/ConfirmDialog";
import type { SourceEditorHandle } from "@/components/SourceEditor";
import { TEXT_INLINE_LIMIT } from "@/components/renderers/registry";
import { sourceLanguage } from "@/lib/documentLanguage";
import { findMistake, type Mistake } from "@/lib/documentMistakes";
import { formatBytes } from "@/lib/format";
import { useUnsavedChangesGuard } from "@/lib/navigationGuard";
import { cn } from "@/lib/utils";
import { Button, IconButton } from "./button";
import { BarButton } from "./code-bar";
import { Loading, Note, Say } from "./say";
import { Sheet } from "./sheet";
import { TextAreaField } from "./text-field";

// The editor and its languages are a large part of the portal's code, and most
// visits only read.
const SourceEditor = React.lazy(() => import("@/components/SourceEditor").then((m) => ({ default: m.SourceEditor })));

export interface NewerVersion {
  /** "Lena Fischer saved a newer version 4 minutes ago." */
  title: string;
  /** "The version by Lena Fischer stays in the list of versions." */
  kept: string;
  onCompare?: (mine: string) => void;
  onKeep: (mine: string) => Promise<void>;
  onUse: () => void;
}

export interface CodeFileProps {
  name: string;
  /** What people call it, where that is not the name of the file. */
  title?: string;
  contentType: string;
  /** The text as it was last saved. */
  text: string;
  /** Where the file is, when it is not here to be read. */
  state?: "loading" | "failed" | { tooLarge: number };
  onBack: () => void;
  onRetry?: () => void;
  onDownload?: () => void;
  /** Saves a new text, and fails when it was not saved. Leave it out for someone who can only read. */
  onSave?: (text: string) => Promise<void>;
  /** What a mistake in the file does: "The automation will fail the next time it runs." */
  whenBroken: string;
  /** Someone else saved while this one was being written. */
  newer?: NewerVersion;
  /** Whoever opened it came to write. */
  startEditing?: boolean;
  /** What else goes with a save, above the text while it is written: a description, or who reads it. */
  extra?: (dirty: boolean) => React.ReactNode;
  /** Why it cannot be saved yet, such as a description that is too long. */
  held?: string;
  /** Posts a comment on lines, counted from 1. */
  onComment?: (lines: { from: number; to: number }, text: string) => Promise<void>;
  className?: string;
}

type Question = "" | "leave" | "discard" | "broken" | "newer";
type Saving = "" | "busy" | "failed" | "large";
interface Lines {
  from: number;
  to?: number;
}

const titleOf = ({ title, name }: CodeFileProps) => title || name;

/**
 * One file, with its name and its actions in the same place wherever a file is
 * opened. It opens for reading. Editing is a step of its own, and nothing is
 * stored until Save.
 */
export function CodeFile(props: CodeFileProps) {
  const { state } = props;
  if (state === undefined) return <OpenFile {...props} />;
  return (
    <Frame {...props} name={titleOf(props)} status={{ loading: "Opening…", failed: "Not opened" }[String(state)] ?? "Not opened, because of its size"}>
      <div className="px-4">{state === "loading" ? <Loading label="Opening the file" /> : <NotOpened {...props} name={titleOf(props)} />}</div>
    </Frame>
  );
}

function NotOpened({ name, state, onRetry, onDownload }: CodeFileProps) {
  if (typeof state !== "object") {
    return <Say error icon={TriangleAlert} title="This file could not be opened" actions={onRetry && <Button type="button" onClick={onRetry}>Try again</Button>}>Your connection may have dropped. Nothing was changed.</Say>;
  }
  return (
    <Say icon={FileCode} title="Too large to edit here" actions={onDownload && <Button type="button" onClick={onDownload}><Download aria-hidden />Download</Button>}>
      {name} is {formatBytes(state.tooLarge)}. Files up to {formatBytes(TEXT_INLINE_LIMIT)} can be opened here. Download it, change it on your computer, then upload it as a new version.
    </Say>
  );
}

function Frame({ name, status, onBack, actions, notes, className, children }: { name: string; status: string; onBack: () => void; actions?: React.ReactNode; notes?: React.ReactNode; className?: string; children: React.ReactNode }) {
  return (
    <section className={cn("flex min-h-95 w-full min-w-0 flex-col bg-card", className)}>
      <div className="flex flex-none flex-wrap items-center gap-2 border-b px-4 py-3 max-md:px-3">
        <IconButton label="Back" onClick={onBack}><ArrowLeft aria-hidden /></IconButton>
        <div className="min-w-0 flex-[1_1_8.75rem]">
          <h2 title={name} className="truncate text-lg font-semibold"><bdi>{name}</bdi></h2>
          <div role="status" className="text-muted-foreground">{status}</div>
        </div>
        {actions}
      </div>
      {notes}
      {children}
    </section>
  );
}

const startOf = ({ startEditing, onSave, text }: CodeFileProps) => (startEditing && onSave ? text : null);

/** What stands in place of a file without text. */
const EmptyFile = ({ canEdit }: { canEdit: boolean }) => <div className="px-4"><Say icon={FileCode} title="This file is empty">{canEdit && "Press Edit to write in it."}</Say></div>;

/** What goes with a save, above the text while it is written. */
const Extra = ({ children }: { children: React.ReactNode }) => <div className="grid flex-none gap-2 px-3.5 py-2.5 empty:hidden">{children}</div>;

function OpenFile(props: CodeFileProps) {
  const { name, contentType, text, onBack, onSave, onComment, newer, whenBroken, className, extra, held } = props;
  const editor = React.useRef<SourceEditorHandle>(null);
  const [draft, setDraft] = React.useState<string | null>(startOf(props));
  const [asking, setAsking] = React.useState<Question>("");
  const [picked, setPicked] = React.useState<Lines | "none" | null>(null);
  const editing = draft !== null;
  const shown = draft ?? text;
  const dirty = shown !== text;
  const canEdit = onSave !== undefined;
  const release = useUnsavedChangesGuard(dirty);
  const { saving, send, reset } = useSaving(shown);
  const mistakeNow = () => findMistake(shown, sourceLanguage(contentType, name));

  // The cursor goes into the text when writing starts, once it can be written in.
  React.useEffect(() => {
    if (editing) editor.current?.focus();
  }, [editing]);

  const drop = () => {
    reset();
    setDraft(null);
  };
  const store = () => { if (onSave) void send(onSave); };
  const save = () => {
    if (!dirty || saving === "busy" || newer || held) return;
    if (mistakeNow()) setAsking("broken");
    else store();
  };
  const orAsk = (question: Question, run: () => void) => () => (dirty ? setAsking(question) : run());
  const answers = {
    leave: () => { release(); onBack(); },
    discard: drop,
    broken: store,
    newer: () => { drop(); newer?.onUse(); },
  };

  return (
    <Frame
      name={titleOf(props)}
      className={className}
      status={sayStatus({ canEdit, editing, dirty, saving, newer: newer !== undefined })}
      onBack={orAsk("leave", onBack)}
      actions={picked
        ? <Picking lines={picked} onCancel={() => setPicked(null)} onComment={onComment} />
        : <Actions canEdit={canEdit} editing={editing} dirty={dirty} busy={saving === "busy"} blocked={newer !== undefined} held={held} onEdit={() => setDraft(text)} onSave={save} onStop={orAsk("discard", drop)} />}
      notes={<Notes newer={newer} text={shown} saving={saving} picked={picked} onAgain={store} onKeep={(keep) => void send(keep)} onUse={orAsk("newer", answers.newer)} />}
    >
      {editing && <Extra>{extra?.(dirty)}</Extra>}
      {shown || editing ? (
        <React.Suspense fallback={<div className="px-4"><Loading label="Opening the file" /></div>}>
          <SourceEditor
            ref={editor}
            fill
            content={shown}
            contentType={contentType}
            fileName={name}
            onChange={setDraft}
            readOnly={!editing || picked !== null}
            onSave={save}
            markedLines={linesOf(picked)}
            onPickLine={picked ? (line) => setPicked((p) => nextLines(p, line)) : undefined}
            tools={!picked && <CommentButton onComment={onComment} dirty={dirty} onPick={() => setPicked("none")} />}
          />
        </React.Suspense>
      ) : <EmptyFile canEdit={canEdit} />}
      <Asking asking={asking} mistakeNow={mistakeNow} whenBroken={whenBroken} onStay={() => setAsking("")} onGo={(question) => { setAsking(""); answers[question](); }} />
    </Frame>
  );
}

function CommentButton({ onComment, dirty, onPick }: { onComment: CodeFileProps["onComment"]; dirty: boolean; onPick: () => void }) {
  if (!onComment) return null;
  return (
    <BarButton reason={dirty && "Save your changes first, so that the lines keep their numbers."} aria-label="Comment on lines" onClick={onPick}>
      <MessageSquare aria-hidden /><span>Comment<span className="max-md:hidden"> on lines</span></span>
    </BarButton>
  );
}

/** Pressing a line chooses it, a second one takes all between them, a third starts again. */
function nextLines(now: Lines | "none" | null, line: number): Lines | "none" {
  if (!now || now === "none" || now.to !== undefined) return { from: line };
  if (now.from === line) return "none";
  return { from: Math.min(now.from, line), to: Math.max(now.from, line) };
}

const NO_LINES: number[] = [];

function linesOf(picked: Lines | "none" | null): number[] {
  if (!picked || picked === "none") return NO_LINES;
  return Array.from({ length: (picked.to ?? picked.from) - picked.from + 1 }, (_, i) => picked.from + i);
}

const sayLines = ({ from, to }: Lines) => (to === undefined ? `line ${from}` : `lines ${from} to ${to}`);

function sayStatus({ canEdit, editing, dirty, saving, newer }: { canEdit: boolean; editing: boolean; dirty: boolean; saving: Saving; newer: boolean }) {
  if (!canEdit) return "You can read this file";
  if (newer) return "Not saved. Choose one of the options below";
  if (saving === "busy") return "Saving…";
  if (dirty) return "Unsaved changes";
  return editing ? "All changes saved" : "Reading";
}

function useSaving(text: string) {
  const [saving, setSaving] = React.useState<Saving>("");
  const send = async (save: (text: string) => Promise<void>) => {
    if (new Blob([text]).size > TEXT_INLINE_LIMIT) {
      setSaving("large");
      return;
    }
    setSaving("busy");
    setSaving(await save(text).then(() => "" as const, () => "failed" as const));
  };
  return { saving, send, reset: () => setSaving("") };
}

function Actions({ canEdit, editing, dirty, busy, blocked, held, onEdit, onSave, onStop }: { canEdit: boolean; editing: boolean; dirty: boolean; busy: boolean; blocked: boolean; held?: string; onEdit: () => void; onSave: () => void; onStop: () => void }) {
  const edit = React.useRef<HTMLButtonElement>(null);
  const was = React.useRef(editing);
  React.useEffect(() => {
    if (was.current && !editing) edit.current?.focus();
    was.current = editing;
  }, [editing]);
  if (!canEdit) return null;
  if (!editing) return <Button ref={edit} type="button" onClick={onEdit}><Pencil aria-hidden />Edit</Button>;
  return (
    <>
      <Button type="button" variant="outline" disabled={busy} onClick={onStop}>{dirty ? "Discard" : "Done"}</Button>
      <Button type="button" busy={busy && "Saving…"} disabled={!dirty || blocked} reason={dirty && held} onClick={onSave}>Save</Button>
    </>
  );
}

function Notes({ newer, text, saving, picked, onAgain, onKeep, onUse }: { newer?: NewerVersion; text: string; saving: Saving; picked: Lines | "none" | null; onAgain: () => void; onKeep: (keep: NewerVersion["onKeep"]) => void; onUse: () => void }) {
  const notes = [
    newer && (
      <Note key="newer" tone="warn" title={newer.title}>
        If you save now, your version becomes the current one. {newer.kept}
        <div className="mt-2 flex flex-wrap gap-2">
          {newer.onCompare && <Button type="button" variant="outline" onClick={() => newer.onCompare?.(text)}>See what changed</Button>}
          <Button type="button" variant="outline" busy={saving === "busy" && "Saving…"} onClick={() => onKeep(newer.onKeep)}>Save mine as the new version</Button>
          <Button type="button" variant="outline" onClick={onUse}>Use the newer version</Button>
        </div>
      </Note>
    ),
    saving === "large" && <Note key="large" tone="error" title={`The file is now over ${formatBytes(TEXT_INLINE_LIMIT)}, the most that can be saved here.`} />,
    saving === "failed" && !newer && (
      <Note key="failed" tone="error" title="It could not be saved: the connection dropped.">
        Your changes are still here.
        <div className="mt-2"><Button type="button" variant="outline" onClick={onAgain}>Try again</Button></div>
      </Note>
    ),
    picked && <Note key="lines"><span role="status">{sayPicked(picked)}</span></Note>,
  ].filter(Boolean);
  return notes.length > 0 && <div className="grid flex-none gap-2 px-3.5 py-2.5">{notes}</div>;
}

function sayPicked(picked: Lines | "none") {
  if (picked === "none") return "Press a line. Press a second one to include everything between them.";
  if (picked.to === undefined) return "Press another line to include everything between them, or comment on this one.";
  return `Lines ${picked.from} to ${picked.to} are chosen. Press a line to start again.`;
}

function Picking({ lines, onCancel, onComment }: { lines: Lines | "none"; onCancel: () => void; onComment: CodeFileProps["onComment"] }) {
  const [writing, setWriting] = React.useState(false);
  const [text, setText] = React.useState("");
  const [sending, setSending] = React.useState<"" | "busy" | "failed">("");
  if (lines === "none") return <><Button type="button" variant="outline" onClick={onCancel}>Cancel</Button><Button type="button" disabled>Choose a line</Button></>;
  const post = async () => {
    if (!onComment || !text.trim()) return;
    setSending("busy");
    try {
      await onComment({ from: lines.from, to: lines.to ?? lines.from }, text.trim());
    } catch {
      setSending("failed");
      return;
    }
    setWriting(false);
    onCancel();
  };
  return (
    <>
      <Button type="button" variant="outline" onClick={onCancel}>Cancel</Button>
      <Button type="button" onClick={() => setWriting(true)}><MessageSquare aria-hidden />Comment on {sayLines(lines)}</Button>
      <Sheet
        open={writing}
        kind="small"
        title={`Comment on ${sayLines(lines)}`}
        dirty={text.trim() !== ""}
        busy={sending === "busy"}
        question={{ title: "Throw away your comment?", text: "It has not been posted.", leave: "Throw away", stay: "Keep writing" }}
        onClose={() => { setWriting(false); setText(""); }}
        onSubmit={() => void post()}
        failure={sending === "failed" && "It was not posted. Your comment is still here."}
        footer={<Button type="submit" busy={sending === "busy" && "Posting…"} disabled={!text.trim()}>Post comment</Button>}
      >
        <TextAreaField label="Your comment" help="Everyone who can open this file sees it under Feedback." value={text} onChange={setText} rows={4} />
      </Sheet>
    </>
  );
}

function Asking({ asking, mistakeNow, whenBroken, onStay, onGo }: { asking: Question; mistakeNow: () => Mistake | null; whenBroken: string; onStay: () => void; onGo: (question: Exclude<Question, "">) => void }) {
  if (!asking) return null;
  const mistake = asking === "broken" ? mistakeNow() : null;
  const words = {
    leave: { title: "Leave without saving?", description: "Your changes to this file will be lost.", go: "Leave", stay: "Keep editing" },
    discard: { title: "Discard your changes?", description: "The file goes back to how it was last saved. This cannot be undone.", go: "Discard changes", stay: "Keep editing" },
    broken: { title: "Save it with a mistake in it?", description: mistake && `Line ${mistake.line}: ${mistake.why} ${whenBroken}`, go: "Save anyway", stay: "Go back and fix it" },
    newer: { title: "Use the newer version?", description: "Your unsaved changes will be lost.", go: "Use the newer version", stay: "Keep mine open" },
  }[asking];
  return <ConfirmDialog open onOpenChange={(open) => !open && onStay()} title={words.title} description={words.description} confirmLabel={words.go} cancelLabel={words.stay} onConfirm={() => onGo(asking)} />;
}
