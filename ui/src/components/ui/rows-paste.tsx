import * as React from "react";

import { filled, textOf, type Row, type RowColumn } from "@/lib/rows";
import { readLines, type PastedLine, type Splitter } from "@/lib/rowsPaste";
import { cn } from "@/lib/utils";
import { sayCount } from "@/lib/values";
import { Button } from "./button";
import { Note } from "./say";
import { Sheet } from "./sheet";
import { TextAreaField } from "./text-field";

const STATES: Record<PastedLine["state"], { word: string; tone: string }> = {
  new: { word: "New", tone: "text-ok" },
  change: { word: "Changes", tone: "text-link" },
  same: { word: "Same", tone: "text-muted-foreground" },
  no: { word: "Not added", tone: "text-destructive" },
  heading: { word: "Skipped", tone: "text-muted-foreground" },
};
const DRAWN = 80;

/** "STORE_REGION = south", or with several values, each with the column it goes to. */
function lineText(line: PastedLine, columns: RowColumn[]): string {
  if (!line.row) return line.text.trim().replace(/\t/g, "  ");
  const name = textOf(line.row, columns[0]!.id);
  const value = (id: string) => textOf(line.row!, id);
  if (line.given.length === 0) return name;
  if (line.given.length === 1 && line.given[0] === columns[1]!.id) return `${name} = ${value(line.given[0])}`;
  const labelled = line.given.map((id) => {
    const column = columns.find((c) => c.id === id)!;
    return `${column.label} ${value(id) || (column.empty ?? "empty").toLowerCase()}`;
  });
  return `${name}: ${labelled.join(", ")}`;
}

function nowText({ state, old, row, given, why }: PastedLine, columns: RowColumn[]): string | undefined {
  if (state !== "change") return why;
  const changed = given.filter((id) => old!.cells[id] !== row!.cells[id]);
  const was = (id: string) => textOf(old!, id) || "empty";
  if (given.length === 1) return `Now ${was(given[0]!)}`;
  return `Now ${changed.map((id) => `${columns.find((c) => c.id === id)!.label} ${was(id)}`).join(", ")}`;
}

function Preview({ lines, columns }: { lines: PastedLine[]; columns: RowColumn[] }) {
  return (
    <ul tabIndex={0} aria-label="Preview" className="max-h-55 overflow-y-auto rounded-sm border outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring">
      {lines.slice(0, DRAWN).map((line, i) => (
        <li key={i} className="flex gap-2.5 border-t px-2.5 py-1.5 first:border-t-0">
          <span className={cn("w-17 shrink-0 text-xs font-semibold", STATES[line.state].tone)}>{STATES[line.state].word}</span>
          <span className="grid min-w-0 wrap-anywhere">
            <span className="font-mono text-code">{lineText(line, columns)}</span>
            <span className="text-xs text-muted-foreground empty:hidden">{nowText(line, columns)}</span>
          </span>
        </li>
      ))}
      {lines.length > DRAWN && <li className="border-t px-2.5 py-1.5 text-xs text-muted-foreground">And {sayCount(lines.length - DRAWN)} more</li>}
    </ul>
  );
}

const counted = (lines: PastedLine[], state: PastedLine["state"]) => lines.filter((l) => l.state === state).length;

function sumUp(lines: PastedLine[]): string {
  const words: [PastedLine["state"], string][] = [["new", "new"], ["change", "changed"], ["same", "already added"], ["no", "not added"]];
  return words.map(([state, word]) => ({ n: counted(lines, state), word })).filter(({ n }) => n > 0).map(({ n, word }) => `${n} ${word}`).join(", ") || "Nothing to add";
}

function doWhat(added: number, changed: number): string {
  if (!added && !changed) return "Add";
  if (!added) return `Change ${changed}`;
  return changed ? `Add ${added} and change ${changed}` : `Add ${added}`;
}

function whyNot(over: number, max: number, n: number): string | undefined {
  if (over > 0) return `The list can have up to ${max}.`;
  return n === 0 ? "No values entered yet." : undefined;
}

export interface AddSeveralProps {
  columns: RowColumn[];
  rows: Row[];
  one: string;
  many: string;
  max?: number;
  split?: Splitter;
  /** What a line looks like. */
  help?: string;
  /** What was already pasted. */
  start: string;
  onClose: () => void;
  onAdd: (lines: PastedLine[]) => void;
}

/** A whole list at once. It shows what each line will do before anything is changed. */
export function AddSeveral({ columns, rows, one, many, max = Infinity, split, help, start, onClose, onAdd }: AddSeveralProps) {
  const [text, setText] = React.useState(start);
  const lines = React.useMemo(() => readLines(columns, rows, text, split), [columns, rows, text, split]);
  const added = counted(lines, "new");
  const changed = counted(lines, "change");
  const over = filled(columns, rows).length + added - max;
  return (
    <Sheet
      open
      title={`Add several ${many}`}
      dirty={Boolean(text.trim())}
      question={{ title: "Discard these values?", text: "Your text will be lost.", leave: "Close", stay: "Keep editing" }}
      onClose={onClose}
      onSubmit={() => onAdd(lines)}
      footer={<>
        <Button type="button" variant="outline" onClick={onClose}>Cancel</Button>
        <Button type="submit" reason={whyNot(over, max, added + changed)}>{doWhat(added, changed)}</Button>
      </>}
    >
      <TextAreaField label={help ?? `One ${one} per line`} required rows={6} value={text} onChange={setText} />
      {text.trim() ? <p role="status" className="font-semibold">{sumUp(lines)}</p> : <p className="text-muted-foreground">You can review the values before they are added.</p>}
      {over > 0 && <Note tone="warn">The list can have up to {max}. Remove {over} to continue.</Note>}
      {lines.length > 0 && <Preview lines={lines} columns={columns} />}
    </Sheet>
  );
}
