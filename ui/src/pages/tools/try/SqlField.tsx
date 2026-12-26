import { useEffect, useRef, useState } from "react";
import { Table2 } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Picker } from "@/components/ui/picker";
import { TextAreaField } from "@/components/ui/text-field";
import { useIsMobile } from "@/hooks/useIsMobile";
import { tableSource, useColumnsOf } from "./tables";

/** Puts a word where the cursor is, with a space around it where one is missing. */
export function putAt(text: string, from: number, to: number, word: string): { text: string; at: number } {
  const before = text.slice(0, from);
  const after = text.slice(to);
  const start = `${before}${before && !/[\s(,.]$/.test(before) ? " " : ""}${word}`;
  return { text: `${start}${after && !/^[\s),.;]/.test(after) ? " " : ""}${after}`, at: start.length };
}

/** Tables of the catalog, open for typing. It gives no name when nothing was chosen. */
function TablePicker({ onPick }: { onPick: (name?: string) => void }) {
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => box.current?.querySelector<HTMLElement>("[role=combobox]")?.focus(), []);
  return (
    <div ref={box} className="flex items-start gap-2">
      <Picker label="Table to insert" source={tableSource} value={[]} onChange={([name]) => onPick(name)} />
      <Button type="button" variant="ghost" onClick={() => onPick()}>Cancel</Button>
    </div>
  );
}

/** A query, with the tables and columns of the catalog to put into it. */
export function SqlField({ label, help, required, value, onChange }: { label: string; help: React.ReactNode; required: boolean; value: string; onChange: (sql: string) => void }) {
  const phone = useIsMobile();
  const box = useRef<HTMLDivElement>(null);
  const [choosing, setChoosing] = useState(false);
  const tables = useColumnsOf(value);
  const put = (word: string) => {
    const area = box.current?.querySelector("textarea");
    if (!area) return;
    const next = putAt(value, area.selectionStart, area.selectionEnd, word);
    onChange(next.text);
    setTimeout(() => {
      area.focus();
      area.setSelectionRange(next.at, next.at);
    });
  };
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-2">
      <div ref={box}><TextAreaField label={label} help={help} required={required} missing="Write a query." code rows={phone ? 8 : 10} value={value} onChange={onChange} /></div>
      {choosing
        ? <TablePicker onPick={(name) => { setChoosing(false); if (name) put(name); }} />
        : <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" onClick={() => setChoosing(true)}><Table2 aria-hidden />Insert a table</Button>}
      {tables.map(({ table, columns }) => (
        <div key={table} role="group" aria-label={`Columns of ${table}`} className="flex max-h-32 flex-wrap items-center gap-1.5 overflow-y-auto">
          <span className="text-muted-foreground">Columns of {table}</span>
          {columns.map((c) => <Button key={c} type="button" variant="outline" className="h-7 px-2 font-mono text-code max-md:h-11" aria-label={`Insert ${c}`} onClick={() => put(c)}>{c}</Button>)}
        </div>
      ))}
    </div>
  );
}
