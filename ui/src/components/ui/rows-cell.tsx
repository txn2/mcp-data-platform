import * as React from "react";

import { afterPress } from "@/lib/afterPress";
import { isText, textOf, type Cell, type Row, type RowColumn } from "@/lib/rows";
import { cn } from "@/lib/utils";
import { boxClass } from "./field";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "./select";

export interface CellProps {
  column: RowColumn;
  row: Row;
  /** Its place in the whole list, from 1. */
  number: number;
  name: string;
  /** For the way to it from the top of a form. */
  id?: string;
  problem?: string;
  onChange: (value: Cell) => void;
  onLeave: () => void;
  onKeyDown: (e: React.KeyboardEvent<HTMLInputElement>) => void;
  onPaste: (e: React.ClipboardEvent<HTMLInputElement>) => void;
}

/** On a phone the values stand one above the other, each with its label. */
const PhoneLabel = ({ children }: { children: React.ReactNode }) => <span aria-hidden className="text-xs text-muted-foreground md:hidden">{children}</span>;

export const cellName = (column: string, row: string) => `cell-${column}-${row}`;

function TextCell({ column, row, number, id, problem, onChange, onLeave, onKeyDown, onPaste }: CellProps) {
  const own = React.useId();
  const value = String(row.cells[column.id] ?? "");
  return (
    <>
      <input
        id={id}
        data-focus={cellName(column.id, row.id)}
        className={cn(boxClass, column.code && "font-mono")}
        value={value}
        placeholder={column.placeholder}
        // A value longer than its box is read in full here.
        title={value.length > 24 ? value : undefined}
        aria-label={`${column.label}, row ${number}`}
        aria-invalid={problem ? true : undefined}
        aria-describedby={problem ? own : undefined}
        autoComplete="off"
        spellCheck={column.code ? false : undefined}
        onChange={(e) => onChange(e.target.value)}
        onBlur={() => afterPress(onLeave)}
        onKeyDown={onKeyDown}
        onPaste={onPaste}
      />
      {problem && <div id={own} role="alert" className="text-xs wrap-anywhere text-destructive">{problem}</div>}
    </>
  );
}

export function RowCell(props: CellProps) {
  const { column, row, name, onChange } = props;
  const value = row.cells[column.id];
  if (column.type === "check") {
    return (
      <label className="flex min-h-11 min-w-0 cursor-pointer items-center gap-2 md:min-h-field md:justify-self-start">
        <input
          type="checkbox"
          className="size-4 shrink-0 cursor-pointer accent-primary outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-offset-1 focus-visible:outline-ring"
          checked={value === true}
          aria-label={`${column.label}: ${name}`}
          onChange={(e) => onChange(e.target.checked)}
        />
        <span aria-hidden className="md:hidden">{column.label}</span>
      </label>
    );
  }
  return (
    <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-0.5">
      <PhoneLabel>{column.label}</PhoneLabel>
      {column.type === "list" ? (
        <Select value={String(value)} onValueChange={onChange}>
          <SelectTrigger aria-label={`${column.label}, ${name}`} className="w-full"><SelectValue /></SelectTrigger>
          <SelectContent>{column.options?.map((o) => <SelectItem key={o.value} value={o.value}>{o.label}</SelectItem>)}</SelectContent>
        </Select>
      ) : <TextCell {...props} />}
    </div>
  );
}

function shown(column: RowColumn, row: Row): React.ReactNode {
  const value = row.cells[column.id];
  if (column.type === "check") return value ? "Yes" : "No";
  if (column.type === "list") return column.options?.find((o) => o.value === value)?.label;
  return textOf(row, column.id) || <span className="text-muted-foreground">{column.empty ?? "Empty"}</span>;
}

/** The same value for someone who can only read. */
export function ReadCell({ column, row }: { column: RowColumn; row: Row }) {
  return (
    <div className="min-w-0 py-1.5 wrap-anywhere">
      <span className="text-muted-foreground md:sr-only">{column.label}: </span>
      <span className={cn(isText(column) && column.code && "font-mono text-code")}>{shown(column, row)}</span>
    </div>
  );
}
