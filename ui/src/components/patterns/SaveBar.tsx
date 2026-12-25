import { Button } from "@/components/ui/button";
import type { OpenField } from "@/components/ui/form";
import { plural } from "@/lib/values";

const NAMED = 2;

function sayOpen(open: OpenField[], fine: string): string {
  const needed = open.filter((f) => f.needed).length;
  const wrong = open.length - needed;
  const change = `${wrong === 1 ? "needs" : "need"} a change`;
  if (needed) return `${needed} still needed${wrong ? `, ${wrong} ${change}` : ""}`;
  return wrong ? `${plural(wrong, "field")} ${change}` : fine;
}

function sayChanges(changes: string[]): string {
  if (changes.length === 0) return "You have not changed anything.";
  return `Changed: ${changes.slice(0, NAMED).join(", ")}${changes.length > NAMED ? ` and ${changes.length - NAMED} more` : ""}`;
}

interface Props {
  /** What the button says while something is added: "Add connection". */
  add: string;
  isNew: boolean;
  dirty: boolean;
  busy: boolean;
  /** What takes a while, said beside the button. */
  busyText?: string;
  changes: string[];
  open: OpenField[];
  /** Said when nothing is missing or wrong. */
  fine?: string;
  /** Before the form is sent. */
  onSave?: () => void;
  onCancel: () => void;
}

/** The end of a long editor: saving stays in view, with what is changed or still missing. */
export function SaveBar({ add, isNew, dirty, busy, busyText = "", changes, open, fine = "Everything needed is here.", onSave, onCancel }: Props) {
  const state = isNew ? sayOpen(open, fine) : sayChanges(changes);
  return (
    <div data-slot="save-bar" className="sticky -bottom-3 z-10 -mx-3 sm:-bottom-6 flex flex-wrap items-center gap-2 border-t bg-background px-3 py-2.5">
      <Button type="submit" disabled={!isNew && !dirty} busy={busy && "Saving…"} onClick={onSave}>{isNew ? add : "Save"}</Button>
      <Button type="button" variant="outline" disabled={busy} onClick={onCancel}>Cancel</Button>
      <span role="status" className="min-w-0 text-xs text-muted-foreground wrap-anywhere max-md:w-full">{busy ? busyText : state}</span>
    </div>
  );
}

/** What still stops the form, each with a way to it. */
export function OpenFields({ title, fields }: { title: string; fields: OpenField[] }) {
  if (fields.length === 0) return null;
  return (
    <div>
      <p className="text-muted-foreground">{title}</p>
      <ul>{fields.map((f) => <li key={f.id}><Button type="button" variant="link" wrap className="justify-start px-0 max-md:min-w-11" onClick={f.show}>{f.label}</Button></li>)}</ul>
    </div>
  );
}
