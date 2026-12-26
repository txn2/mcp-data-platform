import { Plus, X } from "lucide-react";

import { Button, IconButton } from "@/components/ui/button";
import { ListField } from "@/components/ui/choice-field";
import { DateField } from "@/components/ui/date-field";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import { sayCount } from "@/lib/values";
import { KINDS, newRow, turned, wrongName, wrongValue, type ValueRow } from "./memory";

const FIRST = 40;
const YES_NO = [{ value: "true", label: "Yes" }, { value: "false", label: "No" }];

function Value({ row, onChange }: { row: ValueRow; onChange: (row: ValueRow) => void }) {
  const set = (text: string) => onChange({ ...row, text });
  const check = (text: string) => wrongValue({ ...row, text });
  switch (row.kind) {
    case "empty": return <p className="text-muted-foreground">It has no value.</p>;
    case "yes": return <ListField label="Value" required options={YES_NO} value={row.text} onChange={set} />;
    case "day": return <DateField label="Value" required value={row.text} onChange={set} />;
    case "group": return <TextAreaField label="Value" code required rows={Math.min(8, row.text.split("\n").length + 1)} value={row.text} onChange={set} check={check} />;
    case "number": return <TextField label="Value" required value={row.text} onChange={set} check={check} missing="Enter a number, such as 12 or 0.5." />;
    default: return <TextField label="Value" value={row.text} onChange={set} />;
  }
}

function OneValue({ row, rows, onChange, onRemove }: { row: ValueRow; rows: ValueRow[]; onChange: (row: ValueRow) => void; onRemove: () => void }) {
  return (
    <div role="group" aria-label={row.name || "New value"} className="grid gap-2">
      <div className="grid grid-cols-[minmax(0,1fr)_8.5rem_auto] items-start gap-2">
        <TextField label="Name" code required missing="Enter a name." value={row.name} onChange={(name) => onChange({ ...row, name })} check={(name) => wrongName(rows, { ...row, name })} />
        <ListField label="Type" required options={KINDS} value={row.kind} onChange={(kind) => onChange(turned(row, kind))} />
        <IconButton label={`Take ${row.name || "this value"} out`} className="mt-6" onClick={onRemove}><X aria-hidden /></IconButton>
      </div>
      <Value row={row} onChange={onChange} />
    </div>
  );
}

/** The values one by one. More than fit are changed as text. */
export function ValueFields({ rows, onChange, onText }: { rows: ValueRow[]; onChange: (rows: ValueRow[]) => void; onText: () => void }) {
  return (
    <div className="grid gap-2">
      {rows.length === 0 && <p className="text-muted-foreground">No values.</p>}
      <ul>
        {rows.slice(0, FIRST).map((r) => <li key={r.id} className="border-t py-3 first:border-t-0"><OneValue row={r} rows={rows} onChange={(next) => onChange(rows.map((x) => (x.id === r.id ? next : x)))} onRemove={() => onChange(rows.filter((x) => x.id !== r.id))} /></li>)}
      </ul>
      {rows.length > FIRST && <p className="flex flex-wrap items-center gap-2"><span className="text-xs text-muted-foreground">{sayCount(FIRST)} of {sayCount(rows.length)} are shown.</span><Button type="button" variant="link" onClick={onText}>Edit all as text</Button></p>}
      {rows.length <= FIRST && <div><Button type="button" variant="outline" onClick={() => onChange([...rows, newRow()])}><Plus aria-hidden />Add a value</Button></div>}
    </div>
  );
}
