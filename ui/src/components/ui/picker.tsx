import * as React from "react";
import { Info, TriangleAlert } from "lucide-react";

import type { PickItem } from "@/lib/picker";
import { useLatest } from "@/lib/useLatest";
import { usePicker, type PickerOptions, type PickerState } from "@/lib/pickerState";
import { cn } from "@/lib/utils";
import { Button } from "./button";
import { Field, useField, type ControlProps, type FieldProps } from "./field";
import { PickerBox } from "./picker-box";
import { PickerBrowse } from "./picker-browse";
import { ItemPicture, ItemWords } from "./picker-item";
import { Said } from "./picker-list";
import { Note } from "./say";

const LINK = "h-control px-0 no-underline hover:underline md:h-6.5";

interface Shared extends FieldProps, Omit<PickerOptions, "label" | "value" | "onChange" | "many"> {
  /** What it says with nothing chosen, where that means something: "Every connection". */
  empty?: string;
  /** What to say when a needed value is missing: "Choose a table." */
  missing?: string;
  /** What the choice comes to: "Tells 3 people and 1 channel." */
  note?: React.ReactNode;
  /** The reader may see it and not change it. */
  readOnly?: boolean;
}

function PickField({ empty, missing, note, readOnly, many = false, value, onChange, source, known, max, limit, refuse, ...field }: Shared & Pick<PickerOptions, "value" | "onChange" | "many">) {
  const picker = usePicker({ label: field.label, source, value, onChange, many, known, max, limit, refuse });
  const typed = picker.text.trim() !== "";
  const [one, several] = source.word;
  const { id, message, control } = useField({
    ...field,
    error: picker.problem || field.error,
    blank: value.length === 0 && !typed,
    missing: missing ?? (many ? `Select at least one ${one}.` : `Select one of the ${several}.`),
    check: () => picker.problem || (typed ? `“${picker.text.trim().slice(0, 60)}” is not in the list. Select an item from the list or clear the field.` : ""),
  });
  if (readOnly) return <ReadOnly label={field.label} items={picker.chosen} empty={empty} note={note} className={field.className} />;
  return (
    <Field {...field} id={id} message={picker.open ? "" : message || picker.refusal} note={note}>
      <PickerBox picker={picker} control={control} labelledBy={`${id}-label`} required={field.required} empty={empty} />
      <Around picker={picker} />
    </Field>
  );
}

/** One value the portal knows: a person, a connection, a table, a tag. */
export function PickOneField({ value, onChange, ...rest }: Shared & { value: string | null; onChange: (value: string | null, item: PickItem | null) => void }) {
  return <PickField {...rest} value={value === null ? [] : [value]} onChange={(ids, items) => onChange(ids[0] ?? null, items[0] ?? null)} />;
}

/** Any number of values the portal knows. */
export function PickManyField(props: Shared & { value: string[]; onChange: (value: string[], items: PickItem[]) => void }) {
  return <PickField {...props} many />;
}

/** The picker without a label or help of its own, for a row or a toolbar that names it already. */
export function Picker({ id, invalid, disabled, empty, required, className, onText, ...options }: PickerOptions & {
  id?: string;
  invalid?: boolean;
  disabled?: boolean;
  empty?: string;
  required?: boolean;
  className?: string;
  /** Told what is typed and not chosen, for a page that must not leave it behind. */
  onText?: (text: string) => void;
}) {
  const own = React.useId();
  const picker = usePicker(options);
  const tell = useLatest(onText);
  React.useEffect(() => tell.current?.(picker.text), [picker.text, tell]);
  const wrong = picker.open ? "" : picker.problem || picker.refusal;
  const control: ControlProps = { id: id ?? own, "aria-invalid": invalid || wrong ? true : undefined, "aria-describedby": wrong ? `${own}-error` : undefined, disabled };
  return (
    <div className={cn("grid min-w-0 flex-1 grid-cols-[minmax(0,1fr)] gap-1", className)}>
      <PickerBox picker={picker} control={control} required={required} empty={empty} />
      {wrong && <div id={`${own}-error`} role="alert" className="text-xs wrap-anywhere text-destructive">{wrong}</div>}
      <Around picker={picker} />
    </div>
  );
}

/** What stands under the box: more about the one chosen, what changed since, and what a paste left out. */
function Around({ picker }: { picker: PickerState }) {
  const one = !picker.many && !picker.open && !picker.problem ? picker.chosen[0] : undefined;
  return (
    <>
      {one && !one.trouble && (one.detail || one.mark) && <div className="line-clamp-2 text-xs wrap-anywhere text-muted-foreground">{[one.detail, one.mark].filter(Boolean).join(" · ")}</div>}
      <Troubles items={picker.chosen} />
      {!picker.open && <Said picker={picker} />}
      <NotAdded picker={picker} />
      {picker.browsing && <PickerBrowse picker={picker} start={picker.browsing} />}
    </>
  );
}

/** A choice that no longer works says so where it stands, instead of vanishing. */
function Troubles({ items }: { items: PickItem[] }) {
  return items.filter((i) => i.trouble).map((i) => {
    const Sign = i.minor ? Info : TriangleAlert;
    return (
      <div key={i.id} className={cn("flex gap-1.5 text-xs", i.minor ? "text-muted-foreground" : "text-warn")}>
        <Sign className="mt-0.5 size-3.5 shrink-0" aria-hidden />
        <span className="min-w-0 wrap-anywhere"><bdi>{i.name}</bdi> {i.trouble}.</span>
      </div>
    );
  });
}

const LINES = 6;

function NotAdded({ picker }: { picker: PickerState }) {
  const { missed } = picker;
  if (!missed) return null;
  const rest = missed.list.slice(LINES);
  return (
    <Note tone="warn" title={missed.title}>
      <div role="status" className="sr-only">{missed.title}</div>
      <ul className="my-1 grid gap-0.5">
        {missed.list.slice(0, LINES).map((m) => (
          <li key={m.text} className="flex flex-wrap items-center gap-x-2.5">
            <span className="min-w-0 wrap-anywhere">{m.text.slice(0, 80)}</span>
            <span className="text-xs text-muted-foreground">{m.why}</span>
            {m.guess && <Button type="button" variant="link" wrap className={cn(LINK, "min-h-control py-0 md:min-h-6.5")} onClick={() => picker.useGuess(m)}>Add {m.guess.name} instead</Button>}
            {m.look && !m.guess && <Button type="button" variant="link" className={LINK} onClick={() => picker.lookFor(m)}>Search</Button>}
          </li>
        ))}
        {rest.length > 0 && <li className="text-xs text-muted-foreground">And {rest.length} more: {rest.map((m) => m.text).join(", ").slice(0, 300)}</li>}
      </ul>
      <Button type="button" variant="link" className={LINK} data-pick="missed" onClick={picker.dropMissed}>Close</Button>
    </Note>
  );
}

const READ = 12;

function ReadOnly({ label, items, empty = "Not set", note, className }: { label: string; items: PickItem[]; empty?: string; note?: React.ReactNode; className?: string }) {
  const [all, setAll] = React.useState(false);
  return (
    <div data-slot="field" className={cn("grid min-w-0 grid-cols-[minmax(0,1fr)] gap-1", className)}>
      <span className="font-semibold">{label}</span>
      {items.length === 0 && <span className="text-muted-foreground">{empty}</span>}
      <ul className="grid" aria-label={label} hidden={items.length === 0}>
        {items.slice(0, all ? undefined : READ).map((i) => <li key={i.id} className="flex min-h-9 items-center gap-2.5 py-1"><ItemPicture item={i} /><ItemWords item={i} whole /></li>)}
      </ul>
      {items.length > READ && !all && <Button type="button" variant="link" className={cn(LINK, "justify-self-start")} onClick={() => setAll(true)}>Show all {items.length}</Button>}
      <Troubles items={items} />
      {note && <div className="text-xs text-muted-foreground">{note}</div>}
    </div>
  );
}
