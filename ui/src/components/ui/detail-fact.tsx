import * as React from "react";
import { Pencil, Plus } from "lucide-react";

import { ConfirmDialog } from "@/components/ConfirmDialog";
import { ChangedMeanwhile, isBlankValue, sameValue, saySaveFailed } from "@/lib/detail";
import { useUnsavedChangesGuard } from "@/lib/navigationGuard";
import { toast } from "@/lib/toast";
import { cn } from "@/lib/utils";
import { Button, IconButton } from "./button";
import { Form } from "./form";
import { Note } from "./say";
import { Scrolls } from "./scrolls";

/** One fact beside a page: its name above, its value below, and at most one small button. */
export function SideFact({ label, children, button }: { label: string; children: React.ReactNode; button?: React.ReactNode }) {
  return (
    <div>
      <div className="text-xs text-muted-foreground">{label}</div>
      <div className="flex min-h-7 items-center gap-1">
        <div className="min-w-0 flex-1 wrap-anywhere">{children}</div>
        {button}
      </div>
    </div>
  );
}

export interface EditFactProps<V> {
  label: string;
  value: V;
  show: (value: V) => React.ReactNode;
  /** What the button says while there is nothing: "Add an owner". */
  add: string;
  /** Off for somebody who can only look: an empty fact is then left out. */
  canEdit: boolean;
  /** Throws `ChangedMeanwhile` when somebody else changed it, or an error that says why it was refused. */
  onSave: (value: V, over?: boolean) => Promise<void>;
  /** Somebody else's value was chosen, and is already saved. */
  onTheirs?: (value: V) => void;
  /** The field it is changed in. */
  children: (draft: V, onDraft: (value: V) => void) => React.ReactNode;
  /** Text that explains the whole page: without its name, and cut after three lines. */
  prose?: boolean;
}

type Problem<V> = { failed: string } | { theirs: V; by: string } | null;

function useEditing<V>({ label, value, onSave, onTheirs }: EditFactProps<V>) {
  const [draft, setDraft] = React.useState<{ was: V; now: V } | null>(null);
  const [saving, setSaving] = React.useState(false);
  const [problem, setProblem] = React.useState<Problem<V>>(null);
  const [asking, setAsking] = React.useState(false);
  const dirty = draft !== null && !sameValue(draft.was, draft.now);
  useUnsavedChangesGuard(dirty);
  const close = () => {
    setDraft(null);
    setProblem(null);
    setAsking(false);
  };
  const save = async (over = false) => {
    if (!draft || saving) return;
    if (!dirty) return close();
    setSaving(true);
    setProblem(null);
    try {
      await onSave(draft.now, over);
      close();
      toast({ text: `${label} saved`, undo: () => void onSave(draft.was, true).catch(() => toast({ text: `${label} could not be put back` })) });
    } catch (err) {
      setProblem(err instanceof ChangedMeanwhile ? { theirs: err.theirs as V, by: err.by } : { failed: saySaveFailed(err) });
    } finally {
      setSaving(false);
    }
  };
  return {
    draft, saving, problem, asking, setAsking, close, save,
    open: () => setDraft({ was: value, now: value }),
    change: (now: V) => setDraft((d) => d && { ...d, now }),
    leave: () => (dirty ? setAsking(true) : close()),
    takeTheirs: (theirs: V) => {
      onTheirs?.(theirs);
      close();
    },
  };
}

type Editing<V> = ReturnType<typeof useEditing<V>>;

const FIELDS = "input:not(:disabled), textarea:not(:disabled), select:not(:disabled), [role=combobox]";

/**
 * A fact that is changed where it is read. Nothing is lost without asking, a
 * save can be taken back, and when somebody else changed it meanwhile both
 * values are shown.
 */
export function EditFact<V>(props: EditFactProps<V>) {
  const { label, value, show, add, canEdit, prose = false, children } = props;
  const editing = useEditing(props);
  const box = React.useRef<HTMLDivElement>(null);
  const open = editing.draft !== null;
  const was = React.useRef(open);
  // The cursor goes into the field, and back to the button it came from.
  React.useEffect(() => {
    if (was.current === open) return;
    was.current = open;
    box.current?.querySelector<HTMLElement>(open ? FIELDS : "[data-edit]")?.focus();
  }, [open]);
  const blank = isBlankValue(value);
  if (!open && blank && !canEdit) return null;
  if (open) return <div ref={box}><Editor editing={editing} label={label}>{children(editing.draft!.now, editing.change)}</Editor></div>;
  const change = canEdit && <IconButton data-edit label={`Change ${label.toLowerCase()}`} size="icon-sm" onClick={editing.open}><Pencil aria-hidden /></IconButton>;
  if (blank) return <div ref={box}><Button data-edit type="button" variant="link" className="-ml-1 px-1 no-underline hover:underline" onClick={editing.open}><Plus aria-hidden />{add}</Button></div>;
  return <div ref={box}>{prose ? <Prose button={change}>{show(value)}</Prose> : <SideFact label={label} button={change}>{show(value)}</SideFact>}</div>;
}

function Editor<V>({ editing, label, children }: { editing: Editing<V>; label: string; children: React.ReactNode }) {
  const { saving, problem, save, leave, close, asking, setAsking, takeTheirs } = editing;
  const theirs = problem && "theirs" in problem ? problem : null;
  const keys = (e: React.KeyboardEvent) => {
    if (e.key === "Escape" && !e.defaultPrevented && !asking) leave();
    if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) e.currentTarget.querySelector("form")?.requestSubmit();
  };
  return (
    <div className="max-w-205 border-l-3 border-l-primary pl-2.5" onKeyDown={keys}>
      <Form className="gap-2" onSubmit={() => void save()}>
        {children}
        {problem && "failed" in problem && <Note tone="error">{problem.failed}</Note>}
        {theirs
          ? <Clash by={theirs.by} theirs={theirs.theirs} saving={saving} onMine={() => void save(true)} onTheirs={() => takeTheirs(theirs.theirs)} />
          : <div className="flex flex-wrap gap-2"><Button type="submit" busy={saving && "Saving…"}>Save</Button><Button type="button" variant="outline" disabled={saving} onClick={close}>Cancel</Button></div>}
      </Form>
      <ConfirmDialog
        open={asking}
        onOpenChange={setAsking}
        title={`Leave without saving the ${label.toLowerCase()}?`}
        description="What you changed is not kept."
        confirmLabel="Leave without saving"
        cancelLabel="Keep editing"
        onConfirm={close}
      />
    </div>
  );
}

function Clash<V>({ by, theirs, saving, onMine, onTheirs }: { by: string; theirs: V; saving: boolean; onMine: () => void; onTheirs: () => void }) {
  const said = Array.isArray(theirs) ? theirs.join(", ") : String(theirs ?? "");
  return (
    <div role="alert">
      <Note tone="warn" title={`${by} changed this while you were editing`}>
        <Scrolls label="What they wrote" className="my-1 max-h-40">{said || "They removed it."}</Scrolls>
        <div className="flex flex-wrap gap-2">
          <Button type="button" variant="outline" busy={saving && "Saving…"} onClick={onMine}>Keep mine</Button>
          <Button type="button" variant="outline" disabled={saving} onClick={onTheirs}>Use theirs</Button>
        </div>
      </Note>
    </div>
  );
}

/** Text of up to three lines, with the rest one press away. */
function Prose({ children, button }: { children: React.ReactNode; button: React.ReactNode }) {
  const [all, setAll] = React.useState(false);
  const [cut, setCut] = React.useState(false);
  const text = React.useRef<HTMLParagraphElement>(null);
  React.useLayoutEffect(() => {
    const el = text.current;
    if (el && !all) setCut(el.scrollHeight > el.clientHeight + 1);
  }, [children, all]);
  return (
    <div className="flex max-w-205 items-start gap-2">
      <div className="min-w-0 flex-1 pt-1 md:flex-initial">
        <p ref={text} className={cn("wrap-anywhere whitespace-pre-line", !all && "line-clamp-3")}>{children}</p>
        {(cut || all) && <Button type="button" variant="link" className="-ml-1 px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show less" : "Show all of it"}</Button>}
      </div>
      {button}
    </div>
  );
}
