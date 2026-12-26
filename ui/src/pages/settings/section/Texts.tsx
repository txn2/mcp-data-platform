import { useMemo, useState } from "react";

import { Rows } from "@/components/ui/rows";
import { sameValue } from "@/lib/detail";
import { filled, newRow, textOf, type Row, type RowColumn } from "@/lib/rows";

interface TextsProps {
  label: string;
  /** One of them inside a sentence: "website". */
  one: string;
  many?: string;
  help?: string;
  placeholder?: string;
  max: number;
  /** What is wrong with one of them, or "". */
  check?: (text: string) => string;
  /** Tidies one of them once it was typed. */
  fix?: (text: string) => string;
  value: string[];
  onChange: (value: string[]) => void;
}

const COLUMN = "text";

/** A list of short texts, such as addresses, each in a row of its own. A pasted list fills several. */
export function Texts({ label, one, many, help, placeholder, max, check, fix, value, onChange }: TextsProps) {
  const columns = useMemo<RowColumn[]>(() => [{ id: COLUMN, label: one.charAt(0).toUpperCase() + one.slice(1), placeholder, check, fix }], [one, placeholder, check, fix]);
  const toRows = (texts: string[]) => texts.map((t) => newRow(columns, [t]));
  const [rows, setRows] = useState<Row[]>(() => toRows(value));
  const read = (r: Row[]) => filled(columns, r).map((x) => textOf(x, COLUMN));
  // Rows keep an empty one that is being typed in. A value from elsewhere takes their place.
  if (!sameValue(read(rows), value)) setRows(toRows(value));
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-1">
      <span aria-hidden className="font-semibold">{label}</span>
      {help && <p className="text-xs text-muted-foreground">{help}</p>}
      <Rows label={label} one={one} many={many} columns={columns} rows={rows} max={max} onChange={(next) => { setRows(next); onChange(read(next)); }} />
    </div>
  );
}
