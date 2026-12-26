import { useRef } from "react";
import { Plus, X } from "lucide-react";

import { Button } from "@/components/ui/button";
import { ListField, SegmentField } from "@/components/ui/choice-field";
import { PickManyField } from "@/components/ui/picker";
import { NumberField } from "@/components/ui/quantity-field";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import type { PickItem } from "@/lib/picker";
import { toast } from "@/lib/toast";
import { sayValue, type Arg } from "../args";
import { isFilled, isValues, readAny, widgetOf, type Draft, type DraftValues, type Widget } from "./draft";
import { SqlField } from "./SqlField";
import { labelOf } from "./words";
import { Within } from "./Within";

interface FieldOf {
  arg: Arg;
  value: Draft | undefined;
  onChange: (value: Draft) => void;
  /** Something has to be filled in here now. */
  needed: boolean;
}

const LONG_TEXT = /^(text|body|content|message|markdown|html|description|prompt|script|code|query)$/;
const NOT_SET = "-";

function Help({ arg: { about, fallback, kind } }: { arg: Arg }) {
  const ends = about && !/[.!?]$/.test(about) ? "." : "";
  return <>{about}{ends}{fallback !== undefined && ` Default: ${sayValue(fallback)}.`}{kind === "any" && " Text, or any value as JSON."}</>;
}

const withHelp = (arg: Arg) => (arg.about || arg.fallback !== undefined || arg.kind === "any" ? <Help arg={arg} /> : undefined);

function wrongText({ minLength, pattern, format }: Arg, text: string): string {
  if (minLength !== undefined && [...text].length < minLength) return `Enter at least ${minLength} characters.`;
  if (format === "date" && !/^\d{4}-\d{2}-\d{2}$/.test(text)) return "Enter the date in the format 2026-12-24.";
  if (pattern && !matches(pattern, text)) return `The value must match the pattern ${pattern}.`;
  return "";
}

/** A pattern this browser cannot read is left to the tool. */
function matches(pattern: string, text: string): boolean {
  try {
    return new RegExp(pattern, "u").test(text);
  } catch {
    return true;
  }
}

function Entries({ arg, value, onChange, needed }: FieldOf) {
  const list = (value ?? []) as string[];
  const { kind, choices } = arg.item!;
  const item = (text: string): PickItem => ({ id: text, name: text });
  const typed = (text: string) => {
    const t = text.trim();
    if (!t || (kind !== "text" && !Number.isFinite(Number(t)))) return null;
    return item(t);
  };
  const source = choices
    ? { word: ["value", "values"] as [string, string], placeholder: "Search values", items: choices.map(item) }
    : { word: ["entry", "entries"] as [string, string], placeholder: kind === "text" ? "Enter a value and press Enter" : "Enter a number and press Enter", items: [], accept: typed };
  return <PickManyField label={labelOf(arg.name)} help={withHelp(arg)} required={needed} missing="Add at least one entry." source={source} known={list.map(item)} value={list} onChange={onChange} />;
}

function wrongJson({ kind }: Arg, text: string): string {
  if (kind === "any") return "";
  const read = readAny(text);
  if (kind === "object") return isValues(read) ? "" : "Enter an object as JSON in { }.";
  return Array.isArray(read) ? "" : "Enter a list as JSON in [ ].";
}

const named = ({ arg, needed }: FieldOf) => ({ label: labelOf(arg.name), help: withHelp(arg), required: needed });
const textIn = ({ value }: FieldOf) => String(value ?? "");
const fillIn = ({ arg }: FieldOf) => `Enter a value for “${labelOf(arg.name)}”.`;

function TextOf(props: FieldOf) {
  const { arg, onChange } = props;
  const field = { ...named(props), value: textIn(props), onChange, max: arg.maxLength, missing: fillIn(props), check: (t: string) => wrongText(arg, t) };
  return LONG_TEXT.test(arg.name) ? <TextAreaField {...field} rows={4} /> : <TextField {...field} />;
}

function ChoiceOf(props: FieldOf) {
  const { arg, needed, onChange } = props;
  const options = arg.choices!.map((c) => ({ value: c, label: c }));
  return <ListField {...named(props)} value={textIn(props) || (needed ? null : NOT_SET)} onChange={(v) => onChange(v === NOT_SET ? "" : v)} options={needed ? options : [{ value: NOT_SET, label: "Not set" }, ...options]} />;
}

const NumberOf = (props: FieldOf) => <NumberField {...named(props)} min={props.arg.min} max={props.arg.max} decimals={props.arg.kind === "number"} value={(props.value ?? null) as number | null} onChange={props.onChange} />;
const YesNoOf = (props: FieldOf) => <SegmentField {...named(props)} value={textIn(props)} onChange={props.onChange} options={[{ value: "", label: "Not set" }, { value: "yes", label: "Yes" }, { value: "no", label: "No" }]} />;
const JsonOf = (props: FieldOf) => <TextAreaField {...named(props)} code rows={4} value={textIn(props)} onChange={props.onChange} missing={fillIn(props)} check={(t) => wrongJson(props.arg, t)} />;
const SqlOf = (props: FieldOf) => <SqlField {...named(props)} value={textIn(props)} onChange={props.onChange} />;

function Frame({ arg, needed, children }: { arg: Arg; needed: boolean; children: React.ReactNode }) {
  return (
    <fieldset className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-3.5 rounded-md border p-3.5">
      <legend className="-ml-1 px-1 font-semibold">{labelOf(arg.name)}{!needed && <span className="ml-1.5 text-xs font-normal text-muted-foreground">Optional</span>}</legend>
      {arg.about && <p className="text-muted-foreground">{arg.about}</p>}
      {children}
    </fieldset>
  );
}

/** What is needed inside is needed only once something is filled in there. */
const inside = (arg: Arg, value: Draft | undefined, needed: boolean) => needed || isFilled(arg, value);

function Group({ arg, value, onChange, needed }: FieldOf) {
  return (
    <Frame arg={arg} needed={needed}>
      <Within place={labelOf(arg.name)}><ArgFields args={arg.fields!} values={(value ?? {}) as DraftValues} onChange={onChange} needed={inside(arg, value, needed)} /></Within>
    </Frame>
  );
}

function Groups({ arg, value, onChange, needed }: FieldOf) {
  const list = (value ?? []) as DraftValues[];
  const label = labelOf(arg.name);
  const box = useRef<HTMLDivElement>(null);
  const add = () => {
    onChange([...list, {}]);
    setTimeout(() => box.current?.querySelector<HTMLElement>("[role=group]:last-of-type :is(input, textarea, button[role=combobox])")?.focus());
  };
  const remove = (i: number) => {
    onChange(list.filter((_, j) => j !== i));
    toast({ text: `Entry ${i + 1} was removed`, undo: () => onChange(list) });
  };
  const least = needed ? 1 : 0;
  return (
    <Frame arg={arg} needed={needed}>
      <div ref={box} className="grid grid-cols-[minmax(0,1fr)] gap-3.5 empty:hidden">
        {list.map((one, i) => (
          <div key={i} role="group" aria-label={`${label} ${i + 1}`} className="grid grid-cols-[minmax(0,1fr)] gap-3 border-t pt-3 first:border-t-0 first:pt-0">
            <div className="flex items-center gap-3"><b>{i + 1}</b>{list.length > least && <Button type="button" variant="link" className="px-1" aria-label={`Remove ${label} ${i + 1}`} onClick={() => remove(i)}><X aria-hidden />Remove</Button>}</div>
            <Within place={`${label}, ${i + 1}`}><ArgFields args={arg.item!.fields!} values={one} onChange={(next) => onChange(list.map((x, j) => (j === i ? next : x)))} needed /></Within>
          </div>
        ))}
      </div>
      <Button type="button" variant="outline" className="justify-self-start" onClick={add}><Plus aria-hidden />{list.length ? "Add another" : "Add"}</Button>
    </Frame>
  );
}

const FIELDS: Record<Widget, React.ComponentType<FieldOf>> = { sql: SqlOf, text: TextOf, choice: ChoiceOf, yesno: YesNoOf, number: NumberOf, entries: Entries, json: JsonOf, group: Group, groups: Groups };

/** One field for each argument, the needed ones first, and those of objects and lists in frames of their own. */
export function ArgFields({ args, values, onChange, needed }: { args: Arg[]; values: DraftValues; onChange: (values: DraftValues) => void; needed: boolean }) {
  return [...args.filter((a) => a.needed), ...args.filter((a) => !a.needed)].map((arg) => {
    const Field = FIELDS[widgetOf(arg)];
    return <Field key={arg.name} arg={arg} value={values[arg.name]} needed={needed && arg.needed} onChange={(v) => onChange({ ...values, [arg.name]: v })} />;
  });
}
