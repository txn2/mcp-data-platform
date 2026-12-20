import { useId, useState, type ReactNode } from "react";
import { Plus, X } from "lucide-react";
import { useProjectConnections } from "@/api/portal/hooks/linkCandidates";
import { UserPicker } from "@/components/UserPicker";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { LABELED_TYPES } from "./attributeFormat";
import { newEntry, type DraftEntry, type EditableAttribute } from "./attributeDraft";

// AttributeEditor is the control one attribute is set with, by its type
// (#3156): a line, a paragraph, a number with its unit, an amount with its
// currency, a day, options, or several entries that each carry a label.

export interface Choosable {
  key: string;
  label: string;
}

interface EditorProps {
  attribute: EditableAttribute;
  entries: DraftEntry[];
  onChange: (entries: DraftEntry[]) => void;
  /** Names the first box, for the attribute's own label. */
  id: string;
  invalid?: boolean;
  /** Options held and no longer offered: kept until another is chosen. */
  kept?: Choosable[];
}

const SELECT = "h-9 w-full rounded-md border bg-background px-2 text-sm aria-[invalid=true]:border-destructive";

export function AttributeEditor(props: EditorProps) {
  const { attribute: a, entries, onChange } = props;
  if (a.type === "choice" && a.multiple) return <ChoiceBoxes {...props} />;
  if (a.multiple) return <SeveralEntries {...props} />;
  const entry = entries[0] ?? newEntry(a.currency);
  return (
    <EntryRow
      {...props}
      entry={entry}
      onEntry={(e) => onChange([e])}
    />
  );
}

/** EntryRow is one entry: its label, for a type whose values carry one, and its value. */
function EntryRow({ attribute: a, entry, onEntry, id, invalid, kept }: Omit<EditorProps, "entries" | "onChange"> & { entry: DraftEntry; onEntry: (e: DraftEntry) => void }) {
  const set = (patch: Partial<DraftEntry>) => onEntry({ ...entry, ...patch });
  return (
    <div className="flex min-w-0 flex-1 gap-1.5">
      {a.multiple && LABELED_TYPES.includes(a.type) && (
        <Input aria-label={`Label for this ${a.label.toLowerCase()}`} placeholder="Label" className="w-[92px] shrink-0" maxLength={40} value={entry.label} onChange={(e) => set({ label: e.target.value })} />
      )}
      <div className="min-w-0 flex-1">
        <ValueBox attribute={a} id={id} invalid={invalid} kept={kept} entry={entry} set={set} />
      </div>
    </div>
  );
}

interface BoxProps {
  attribute: EditableAttribute;
  id: string;
  invalid?: boolean;
  kept?: Choosable[];
  entry: DraftEntry;
  set: (patch: Partial<DraftEntry>) => void;
}

const INPUT_TYPE: Partial<Record<EditableAttribute["type"], string>> = { date: "date", email: "email", phone: "tel", link: "url" };

const YES_NO: Choosable[] = [
  { key: "yes", label: "Yes" },
  { key: "no", label: "No" },
];

/** withKept is an attribute's options, then the retired ones an item still holds. */
const withKept = (a: EditableAttribute, kept: Choosable[] = []): Choosable[] => [...(a.options ?? []), ...kept.map((o) => ({ key: o.key, label: `${o.label} (retired)` }))];

/** The box of each type that is not a plain input. */
const BOXES: Partial<Record<EditableAttribute["type"], (props: BoxProps) => ReactNode>> = {
  long_text: ({ id, invalid, entry, set }) => <Textarea id={id} rows={3} aria-invalid={invalid} value={entry.text} onChange={(e) => set({ text: e.target.value })} />,
  choice: (props) => <OptionSelect {...props} options={withKept(props.attribute, props.kept)} />,
  yes_no: (props) => <OptionSelect {...props} options={YES_NO} />,
  person: ({ id, invalid, entry, set }) => <UserPicker id={id} invalid={invalid} value={entry.text} onChange={(text) => set({ text })} placeholder="Name or email" />,
  connection: (props) => <ConnectionBox {...props} />,
  money: (props) => <NumberBox {...props} />,
  number: (props) => <NumberBox {...props} />,
  whole_number: (props) => <NumberBox {...props} />,
};

function ValueBox(props: BoxProps) {
  const { attribute: a, id, invalid, entry, set } = props;
  const box = BOXES[a.type];
  if (box) return <>{box(props)}</>;
  return <Input id={id} type={INPUT_TYPE[a.type] ?? "text"} aria-invalid={invalid} value={entry.text} onChange={(e) => set({ text: e.target.value })} />;
}

function OptionSelect({ id, invalid, entry, set, options }: BoxProps & { options: Choosable[] }) {
  return (
    <select id={id} className={SELECT} aria-invalid={invalid} value={entry.text} onChange={(e) => set({ text: e.target.value })}>
      <option value="">Not set</option>
      {options.map((o) => (
        <option key={o.key} value={o.key}>
          {o.label}
        </option>
      ))}
    </select>
  );
}

/** NumberBox is a number with its unit after it, or an amount with its currency. */
function NumberBox({ attribute: a, id, invalid, entry, set }: BoxProps) {
  return (
    <div className="flex items-center gap-1.5">
      <Input id={id} inputMode={a.type === "whole_number" ? "numeric" : "decimal"} aria-invalid={invalid} value={entry.text} onChange={(e) => set({ text: e.target.value })} />
      {a.type === "money" && (
        <Input aria-label={`Currency of ${a.label}`} placeholder="USD" maxLength={3} className="w-[72px] shrink-0 uppercase" value={entry.currency} onChange={(e) => set({ currency: e.target.value.toUpperCase() })} />
      )}
      {a.unit && <span className="shrink-0 text-sm text-muted-foreground">{a.unit}</span>}
    </div>
  );
}

/** ConnectionBox is a connection by name, offering the ones the reader sees. */
function ConnectionBox({ id, invalid, entry, set }: BoxProps) {
  const listID = useId();
  const names = useProjectConnections().data ?? [];
  return (
    <>
      <Input id={id} list={listID} placeholder="The connection's name" aria-invalid={invalid} value={entry.text} onChange={(e) => set({ text: e.target.value })} />
      <datalist id={listID}>
        {names.map((n) => (
          <option key={n} value={n} />
        ))}
      </datalist>
    </>
  );
}

/** SeveralEntries is an attribute's entries, each removed on its own, and Add another. */
function SeveralEntries({ attribute: a, entries, onChange, id, invalid }: EditorProps) {
  // One empty entry to type in, the same one on every render so it keeps the focus.
  const [blank] = useState(() => newEntry());
  const shown = entries.length > 0 ? entries : [blank];
  return (
    <div className="space-y-1.5">
      {shown.map((entry, i) => (
        <div key={entry.row} className="flex items-center gap-1.5">
          <EntryRow attribute={a} id={i === 0 ? id : `${id}-${i}`} invalid={invalid} entry={entry} onEntry={(e) => onChange(shown.map((x, j) => (j === i ? e : x)))} />
          <Button type="button" variant="ghost" size="icon-xs" aria-label={`Remove ${entry.label || entry.text || a.label}`} onClick={() => onChange(shown.filter((_, j) => j !== i))}>
            <X />
          </Button>
        </div>
      ))}
      <Button type="button" variant="ghost" size="sm" onClick={() => onChange([...shown, newEntry()])}>
        <Plus />
        Add another
      </Button>
    </div>
  );
}

/** ChoiceBoxes is a choice that takes several options. */
function ChoiceBoxes({ attribute: a, entries, onChange, id, kept = [] }: EditorProps) {
  const chosen = new Set(entries.map((e) => e.text));
  const toggle = (key: string) => onChange(chosen.has(key) ? entries.filter((e) => e.text !== key) : [...entries, newEntry("", key)]);
  return (
    <div id={id} role="group" aria-label={a.label} className="flex flex-wrap gap-x-4 gap-y-1.5 py-1.5">
      {withKept(a, kept).map((o) => (
        <label key={o.key} className="flex items-center gap-1.5 text-sm">
          <input type="checkbox" checked={chosen.has(o.key)} onChange={() => toggle(o.key)} />
          {o.label}
        </label>
      ))}
    </div>
  );
}
