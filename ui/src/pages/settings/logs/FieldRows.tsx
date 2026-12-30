import { useRef } from "react";
import { ArrowDown, ArrowUp, Plus, Undo2, X } from "lucide-react";

import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { CheckField } from "@/components/ui/choice-field";
import { useField } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useFocusAfter } from "@/lib/boardFocus";
import { plural } from "@/lib/values";
import { NumberSettings } from "../attributeGroups/AttributeSheet";
import { Options } from "../attributeGroups/Options";
import { typeOf } from "../attributeGroups/words";
import { fieldTypes, inUse, nameProblem, newField, type FieldDraft, type LogDraft } from "./logDraft";

const LINE = "grid gap-1.5 @xl:grid-cols-[minmax(0,1fr)_8.5rem_8rem_6rem_2rem] @xl:items-start";
const ENTRY: [string, string] = ["entry", "entries"];
const SEEN = [{ value: "readers", label: "Everyone" }, { value: "managers", label: "Leads only" }] as const;

interface Props {
  draft: LogDraft;
  onFields: (fields: FieldDraft[]) => void;
}

/** The fields of a log in the order of its entry form. */
export function FieldRows({ draft, onFields }: Props) {
  const box = useRef<HTMLDivElement>(null);
  const focus = useFocusAfter(box);
  const { fields } = draft;
  const shown = inUse(draft);
  const change = (id: string, part: Partial<FieldDraft>) => onFields(fields.map((f) => (f.id === id ? { ...f, ...part } : f)));
  const swap = (a: FieldDraft, b?: FieldDraft) => b && onFields(fields.map((f) => (f === a ? b : f === b ? a : f)));
  // What entries hold stays with them. Anything else is gone.
  const drop = (f: FieldDraft) => {
    focus("add-field");
    if (f.uses > 0) change(f.id, { retired: true });
    else onFields(fields.filter((x) => x !== f));
  };
  const add = () => {
    const f = newField();
    focus(`field:${f.id}`);
    onFields([...fields, f]);
  };
  return (
    <div ref={box} role="group" aria-label="Fields" className="@container grid grid-cols-[minmax(0,1fr)] gap-2.5">
      <span className="font-semibold">Fields</span>
      {shown.length > 0 && <div aria-hidden className={`${LINE} hidden text-xs text-muted-foreground @xl:grid`}><span>Name</span><span>Type</span><span>Visible to</span></div>}
      <ul className="grid grid-cols-[minmax(0,1fr)] gap-3 @xl:gap-2">
        {shown.map((f, i) => (
          <Row key={f.id} field={f} at={i} problem={nameProblem(draft, f)} onChange={(part) => change(f.id, part)} onUp={i > 0 ? () => swap(f, shown[i - 1]) : undefined} onDown={i < shown.length - 1 ? () => swap(f, shown[i + 1]) : undefined} onDrop={() => drop(f)} />
        ))}
      </ul>
      <AddField none={shown.length === 0} onAdd={add} />
      <span className="text-xs text-muted-foreground">Every entry also has a day, a person and an optional note.</span>
      <Retired fields={fields.filter((f) => f.retired)} onBack={(f) => { focus(`field:${f.id}`); change(f.id, { retired: false }); }} />
    </div>
  );
}

function AddField({ none, onAdd }: { none: boolean; onAdd: () => void }) {
  const { message, control } = useField({ label: "Fields", blank: false, missing: "", check: () => (none ? "Add at least one field." : "") });
  return (
    <div className="grid justify-items-start gap-1">
      {message && <span id={`${control.id}-error`} role="alert" className="text-xs text-destructive">{message}</span>}
      <Button type="button" variant="outline" id={control.id} data-focus="add-field" onClick={onAdd}><Plus aria-hidden />Add field</Button>
    </div>
  );
}

interface RowProps {
  field: FieldDraft;
  at: number;
  problem: string;
  onChange: (part: Partial<FieldDraft>) => void;
  onUp?: () => void;
  onDown?: () => void;
  onDrop: () => void;
}

const orNot = (act: (() => void) | undefined, why: string) => (act ? { onSelect: act } : { reason: why, onSelect: () => {} });

function Row({ field: f, at, problem, onChange, onUp, onDown, onDrop }: RowProps) {
  const name = f.label.trim() || `field ${at + 1}`;
  const { message, control, leave } = useField({ label: `Field ${at + 1}`, blank: false, missing: "", check: () => problem });
  return (
    <li aria-label={name} className="grid grid-cols-[minmax(0,1fr)] gap-1.5 max-md:border-t max-md:pt-3">
      <div className={LINE}>
        <Input {...control} data-focus={`field:${f.id}`} aria-label={`Name of field ${at + 1}`} aria-describedby={`${control.id}-error`} placeholder="Name" autoComplete="off" maxLength={80} value={f.label} onChange={(e) => onChange({ label: e.target.value })} onBlur={leave} />
        <Type field={f} name={name} onChange={(type) => onChange({ type })} />
        <Choose label={`Who sees ${name}`} value={f.visibility} options={SEEN} onChange={(visibility) => onChange({ visibility })} />
        <CheckField label="Required" value={f.required} onChange={(required) => onChange({ required })} />
        <ActionMenu
          label={`More actions for ${name}`}
          groups={[
            [{ id: "up", label: "Move up", icon: ArrowUp, ...orNot(onUp, "It is already first") }, { id: "down", label: "Move down", icon: ArrowDown, ...orNot(onDown, "It is already last") }],
            [{ id: "remove", label: `Remove ${name}`, icon: X, hint: f.uses > 0 ? `${plural(f.uses, ...ENTRY)} ${f.uses === 1 ? "keeps" : "keep"} it` : undefined, onSelect: onDrop }],
          ]}
        />
      </div>
      <span id={`${control.id}-error`} role="alert" className="text-xs text-destructive empty:hidden">{message}</span>
      <Inside field={f} name={name} onChange={onChange} />
    </li>
  );
}

/** What only some types have: a unit, a currency, options. */
function Inside({ field: f, name, onChange }: { field: FieldDraft; name: string; onChange: RowProps["onChange"] }) {
  if (f.type === "choice") return <div role="group" aria-label={`Options of ${name}`} className="border-l pl-3"><Options options={f.options} nouns={ENTRY} onChange={(options) => onChange({ options })} /></div>;
  const settings = NumberSettings({ draft: f, set: onChange });
  return settings && <div role="group" aria-label={`Settings of ${name}`} className="max-w-80 border-l pl-3">{settings}</div>;
}

function Choose<V extends string>({ label, value, options, onChange }: { label: string; value: V; options: readonly { value: V; label: string }[]; onChange: (value: V) => void }) {
  return (
    <Select value={value} onValueChange={(v) => onChange(v as V)}>
      <SelectTrigger aria-label={label} className="w-full"><SelectValue /></SelectTrigger>
      <SelectContent>{options.map((o) => <SelectItem key={o.value} value={o.value}>{o.label}</SelectItem>)}</SelectContent>
    </Select>
  );
}

/** Entries that hold a value keep its type. */
function Type({ field: f, name, onChange }: { field: FieldDraft; name: string; onChange: (type: FieldDraft["type"]) => void }) {
  if (f.uses > 0) return <span title={`${plural(f.uses, ...ENTRY)} ${f.uses === 1 ? "has" : "have"} a value, so the type cannot be changed.`} className="flex min-h-control items-center">{typeOf(f.type).label}</span>;
  return <Choose label={`Type of ${name}`} value={f.type} options={fieldTypes(f.type)} onChange={onChange} />;
}

/** The fields that are no longer filled in, which entries still hold. */
function Retired({ fields, onBack }: { fields: FieldDraft[]; onBack: (field: FieldDraft) => void }) {
  if (fields.length === 0) return null;
  return (
    <div className="grid gap-1">
      <span id="retired-fields" className="font-semibold">Retired fields</span>
      <ul aria-labelledby="retired-fields" className="grid divide-y rounded-md border px-3">
        {fields.map((f) => (
          <li key={f.id} className="flex flex-wrap items-center justify-between gap-x-3 py-1.5">
            <span className="min-w-0 wrap-anywhere text-muted-foreground">{f.label}, on {plural(f.uses, ...ENTRY)}</span>
            <Button type="button" variant="link" aria-label={`Use ${f.label} again`} onClick={() => onBack(f)}><Undo2 aria-hidden />Use again</Button>
          </li>
        ))}
      </ul>
    </div>
  );
}
