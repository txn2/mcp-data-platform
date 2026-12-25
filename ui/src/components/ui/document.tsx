import * as React from "react";
import { Pencil } from "lucide-react";

import { MarkdownRenderer } from "@/components/renderers/MarkdownRenderer";
import { compareWords } from "@/lib/compare";
import { useUnsavedChangesGuard } from "@/lib/navigationGuard";
import { cn } from "@/lib/utils";
import { Button } from "./button";
import { ChangedWords } from "./compare";
import { DocumentCard, ShowAs } from "./document-parts";
import { boxClass } from "./field";
import { Note } from "./say";
import { Sheet } from "./sheet";

/** From this many characters on, a text starts folded. */
const LONG_TEXT = 420;

export interface WrittenTextProps {
  /** "Description" */
  title: string;
  text: string;
  /** Who changed it last, and when. */
  about?: React.ReactNode;
  /** What to say when nobody wrote anything. */
  none: string;
  max?: number;
  /** Saves a changed text, and fails when it was not saved. Leave it out where the text can only be read. */
  onSave?: (text: string) => Promise<void>;
  /** Someone else saved while this one was being written. */
  newer?: {
    /** "Jordan Lee saved another text a minute ago" */
    title: string;
    text: string;
    /** "Use Jordan’s value" */
    useLabel: string;
    onUse: () => void;
    onKeep: (text: string) => Promise<void>;
  };
}

/** Written text, read where it stands and changed in its place. */
export function WrittenText(props: WrittenTextProps) {
  const [writing, setWriting] = React.useState(false);
  const button = React.useRef<HTMLButtonElement>(null);
  const was = React.useRef(writing);
  React.useEffect(() => {
    if (was.current && !writing) button.current?.focus();
    was.current = writing;
  }, [writing]);
  if (writing && props.onSave) return <Writing {...props} onSave={props.onSave} onDone={() => setWriting(false)} />;
  const { title, text, about, none, onSave } = props;
  return (
    <DocumentCard
      title={title}
      sub={text && about}
      tools={onSave && (
        <Button ref={button} type="button" variant="ghost" aria-label={`${text ? "Change" : "Write it"}: ${title}`} onClick={() => setWriting(true)}>
          <Pencil aria-hidden />{text ? "Change" : "Write it"}
        </Button>
      )}
    >
      {text ? <Reading text={text} /> : <p className="text-muted-foreground">{none}</p>}
    </DocumentCard>
  );
}

/** Written text, folded when it is long. */
export function Reading({ text }: { text: string }) {
  const [all, setAll] = React.useState(false);
  const long = text.length > LONG_TEXT;
  const box = React.useRef<HTMLDivElement>(null);
  // A link the fold hides must not take the cursor.
  const reveal = () => { if (long && !all) setAll(true); };
  return (
    <>
      <div ref={box} onFocus={reveal} className={cn("max-w-[72ch] wrap-anywhere", long && !all && "max-h-47.5 overflow-hidden mask-b-from-70%")}>
        <MarkdownRenderer content={text} bare />
      </div>
      {long && <div><Button type="button" variant="link" className="px-0" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show less" : "Show all of it"}</Button></div>}
    </>
  );
}

type Saving = "" | "busy" | "failed";

function Writing({ title, text, max = 8000, onSave, newer, onDone }: WrittenTextProps & { onSave: (text: string) => Promise<void>; onDone: () => void }) {
  const [draft, setDraft] = React.useState(text);
  const [view, setView] = React.useState<"write" | "preview">("write");
  const [saving, setSaving] = React.useState<Saving>("");
  const [asking, setAsking] = React.useState(false);
  const dirty = draft !== text;
  const release = useUnsavedChangesGuard(dirty);
  const send = async (save: (text: string) => Promise<void>) => {
    if (saving === "busy") return;
    setSaving("busy");
    try {
      await save(draft);
    } catch {
      setSaving("failed");
      return;
    }
    release();
    onDone();
  };
  const save = () => {
    if (newer) return;
    if (dirty) void send(onSave);
    else onDone();
  };
  const cancel = () => (dirty ? setAsking(true) : onDone());
  const key = (e: React.KeyboardEvent) => {
    if ((e.metaKey || e.ctrlKey) && (e.key === "Enter" || e.key === "s")) {
      e.preventDefault();
      save();
    }
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      cancel();
    }
  };
  return (
    <DocumentCard title={title} tools={<ShowAs label="Show" value={view} onChange={setView} options={[{ value: "write", label: "Write" }, { value: "preview", label: "Preview" }]} />}>
      {newer && (
        <Note tone="warn" title={newer.title}>
          <p className="my-1.5 leading-relaxed whitespace-pre-wrap"><ChangedWords words={compareWords(text, newer.text)} /></p>
          <p className="text-muted-foreground">You can still change your own text below before you keep it.</p>
          <div className="mt-2 flex flex-wrap gap-2">
            <Button type="button" variant="outline" busy={saving === "busy" && "Saving…"} onClick={() => void send(newer.onKeep)}>Keep mine</Button>
            <Button type="button" variant="outline" onClick={() => { release(); newer.onUse(); onDone(); }}>{newer.useLabel}</Button>
          </div>
        </Note>
      )}
      {view === "preview"
        ? <div className="max-w-[72ch] wrap-anywhere">{draft.trim() ? <MarkdownRenderer content={draft} bare /> : <p className="text-muted-foreground">Nothing is written yet.</p>}</div>
        : <>
          <textarea autoFocus rows={8} maxLength={max} aria-label={title} className={cn(boxClass, "h-auto min-h-47.5 py-2 leading-relaxed")} value={draft} onChange={(e) => setDraft(e.target.value)} onKeyDown={key} />
          <p className="text-muted-foreground">An empty line starts a paragraph, a dash starts a list.</p>
        </>}
      {saving === "failed" && <Note tone="error" title="It was not saved">The connection dropped. Your text is still here.</Note>}
      {!newer && (
        <div className="flex flex-wrap gap-2">
          <Button type="button" busy={saving === "busy" && "Saving…"} onClick={save}>{saving === "failed" ? "Try again" : "Save"}</Button>
          <Button type="button" variant="outline" disabled={saving === "busy"} onClick={cancel}>Cancel</Button>
        </div>
      )}
      <Sheet open={asking} kind="small" dirty={false} startAt="title" title={`Leave without saving the ${title.toLowerCase()}?`} onClose={() => setAsking(false)}
        footer={<><Button type="button" variant="outline" onClick={() => { release(); onDone(); }}>Leave without saving</Button><Button type="button" onClick={() => setAsking(false)}>Keep editing</Button></>}
      >
        <p>What you changed is not kept.</p>
      </Sheet>
    </DocumentCard>
  );
}
