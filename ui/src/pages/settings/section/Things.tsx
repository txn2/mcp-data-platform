import { useContext, useRef, useState, type ReactNode } from "react";
import { Plus, TriangleAlert } from "lucide-react";

import { Button } from "@/components/ui/button";
import { SectionContext } from "@/components/ui/settings-section";
import { useFocusAfter } from "@/lib/boardFocus";
import { sameValue } from "@/lib/detail";
import { toast } from "@/lib/toast";
import { sayCount } from "@/lib/values";

// A setting that is a list of things, each with a form of its own: budgets,
// sources with their own levels. They are saved with the section.

export interface ThingRow {
  title: string;
  text?: ReactNode;
  /** Something about it does not work any more. */
  trouble?: ReactNode;
}

/** What the form of one thing is given. */
export interface ThingForm<R> {
  /** The one that is changed. Left out for a new one. */
  thing?: R;
  /** The others, which it must not repeat. */
  others: R[];
  onClose: () => void;
  onDone: (thing: R) => void;
}

interface ThingsProps<R> {
  label: string;
  help?: string;
  value: R[];
  /** The saved ones: what differs is marked as not saved. */
  was: R[] | undefined;
  onChange: (value: R[]) => void;
  /** Names a thing within the list, and does not change with it. */
  idOf: (thing: R) => string;
  row: (thing: R) => ThingRow;
  /** "Add size limit" */
  add: string;
  /** "No buckets have a size limit." */
  none: string;
  max?: number;
  form: (props: ThingForm<R>) => ReactNode;
}

const FIRST = 12;

/** Which form is open: that of one thing, or of a new one. */
type Open = { id?: string } | null;

/** The list with everything that can be done to it, and where the cursor goes afterwards. */
function useThings<R>({ value, onChange, idOf, row }: ThingsProps<R>) {
  const box = useRef<HTMLDivElement>(null);
  const focus = useFocusAfter(box);
  const [open, setOpen] = useState<Open>(null);
  const close = () => {
    focus(open?.id ? `change:${open.id}` : "add");
    setOpen(null);
  };
  const done = (thing: R) => {
    const id = open?.id ?? idOf(thing);
    const known = value.some((r) => idOf(r) === id);
    onChange(known ? value.map((r) => (idOf(r) === id ? thing : r)) : [...value, thing]);
    focus(`change:${idOf(thing)}`, "title");
    setOpen(null);
  };
  const remove = (thing: R) => {
    onChange(value.filter((r) => r !== thing));
    focus("title");
    toast({ text: `${row(thing).title} will be removed when you save`, undo: () => onChange(value) });
  };
  return { box, open, setOpen, close, done, remove };
}

export function Things<R>(props: ThingsProps<R>) {
  const { label, help, value, idOf, max = Infinity } = props;
  const { still } = useContext(SectionContext);
  const things = useThings(props);
  const { open } = things;
  const full = value.length >= max;
  const adding = !still && <Button type="button" variant="outline" data-focus="add" disabled={full} onClick={() => things.setOpen({})}><Plus aria-hidden />{props.add}</Button>;
  return (
    <div ref={things.box} role="group" aria-label={label} className="grid grid-cols-[minmax(0,1fr)] gap-2">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="min-w-0 flex-[1_1_16rem]">
          <h3 tabIndex={-1} data-focus="title" className="font-semibold outline-none">{label}{value.length > 0 && <span className="ml-1.5 font-normal text-muted-foreground">{sayCount(value.length)}</span>}</h3>
          {help && <p className="text-xs text-muted-foreground">{help}</p>}
        </div>
        {value.length > 0 && adding}
      </div>
      {value.length === 0 ? <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-dashed p-3"><span>{props.none}</span>{adding}</div> : <List {...props} things={things} />}
      {full && !still && <p className="text-xs text-muted-foreground">The limit is {sayCount(max)}.</p>}
      {open && props.form({ thing: value.find((r) => idOf(r) === open.id), others: value.filter((r) => idOf(r) !== open.id), onClose: things.close, onDone: things.done })}
    </div>
  );
}

function List<R>({ value, was, idOf, row, things }: ThingsProps<R> & { things: ReturnType<typeof useThings<R>> }) {
  const [all, setAll] = useState(false);
  return (
    <>
      <ul>
        {value.slice(0, all ? undefined : FIRST).map((r) => (
          <Row key={idOf(r)} id={idOf(r)} row={row(r)} fresh={!was?.some((w) => sameValue(w, r))} onChange={() => things.setOpen({ id: idOf(r) })} onRemove={() => things.remove(r)} />
        ))}
      </ul>
      {value.length > FIRST && <div><Button type="button" variant="link" className="-ml-1 px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${value.length}`}</Button></div>}
    </>
  );
}

function Row({ id, row: { title, text, trouble }, fresh, onChange, onRemove }: { id: string; row: ThingRow; fresh: boolean; onChange: () => void; onRemove: () => void }) {
  const { still } = useContext(SectionContext);
  return (
    <li className="flex flex-wrap items-start justify-between gap-x-3 gap-y-1 border-t py-2">
      <div className="grid min-w-0 flex-[1_1_14rem] wrap-anywhere">
        <span className="font-medium">{title}{fresh && !still && <span className="ml-1.5 font-normal text-muted-foreground">not saved</span>}</span>
        {text && <span className="text-xs text-muted-foreground">{text}</span>}
        {trouble && <span className="text-warn"><TriangleAlert aria-hidden className="mr-1 inline size-3.5 align-[-2px]" />{trouble}</span>}
      </div>
      {!still && (
        <div className="flex gap-1">
          <Button type="button" variant="link" className="px-1.5" data-focus={`change:${id}`} aria-label={`Change ${title}`} onClick={onChange}>Change</Button>
          <Button type="button" variant="link" className="px-1.5" aria-label={`Remove ${title}`} onClick={onRemove}>Remove</Button>
        </div>
      )}
    </li>
  );
}

/** "portal-files, 500 GB; webhook-archive, 64 GB and 3 more", for the list of what changed. */
export function sayThings(names: string[], none = "none", most = 3): string {
  if (names.length === 0) return none;
  const more = names.length - most;
  return names.slice(0, most).join(", ") + (more > 0 ? ` and ${more} more` : "");
}
