import * as React from "react";
import { ChevronDown, ChevronRight } from "lucide-react";

import { useMissingShape, type OperationRef, type OperationSource, type Schema, type Shapes } from "@/api/apis/operations";
import { Button } from "@/components/ui/button";
import { CodeBlock } from "@/components/ui/code";
import { cn } from "@/lib/utils";
import { sayCount } from "@/lib/values";
import { fieldsOf, rowsOf, schemaText, type FieldRow } from "./shape";

const FIRST = 20;
const MORE = 100;

type Inner = ReturnType<typeof fieldsOf>;

/** What a shape is read from, for the groups that the first answer left out. */
export interface ShapeOwner {
  source: OperationSource;
  op: OperationRef;
  shapes: Shapes;
}

/** The fields of a value, with what is needed first. Groups open one by one, to any depth. */
export function Fields({ owner, fields, label }: { owner: ShapeOwner; fields: Inner; label: string }) {
  const [open, setOpen] = React.useState<ReadonlySet<string>>(new Set());
  const [shown, setShown] = React.useState(FIRST);
  const list = React.useRef<HTMLUListElement>(null);
  const missing = useMissingShape(owner.source, owner.op);
  const rows = rowsOf(fields, owner.shapes, open);
  const turn = (row: FieldRow) => {
    const next = new Set(open);
    if (next.delete(row.key)) return setOpen(next);
    if (row.missing) missing.mutate(row.missing);
    return setOpen(next.add(row.key));
  };
  const more = () => {
    const first = shown;
    setShown(shown + MORE);
    requestAnimationFrame(() => (list.current?.children[first] as HTMLElement | undefined)?.focus());
  };
  return (
    <div className="min-w-0">
      <ul ref={list} aria-label={label} className="min-w-0 divide-y border-t">
        {rows.slice(0, shown).map((row) => <Field key={row.key} row={row} onTurn={() => turn(row)} busy={missing.isPending && missing.variables === row.missing} />)}
      </ul>
      {missing.isError && <p role="alert" className="pt-1 text-destructive">This group could not be loaded. Close it and open it again.</p>}
      {rows.length > shown && <Button type="button" variant="link" className="px-0" onClick={more}>Show {Math.min(MORE, rows.length - shown)} more of {sayCount(rows.length)}</Button>}
    </div>
  );
}

/** Beyond this the lines stop moving in: a phone has no room for ten levels. */
const DEEPEST = 6;

function Field({ row, onTurn, busy }: { row: FieldRow; onTurn: () => void; busy: boolean }) {
  const { name, kind, needed, level, open, description, choices } = row;
  const Arrow = open ? ChevronDown : ChevronRight;
  return (
    <li tabIndex={-1} style={{ paddingLeft: `calc(${Math.min(level, DEEPEST)} * var(--spacing) * 4)` }} className="grid gap-0.5 py-1.5 outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring">
      <div className="flex min-w-0 flex-wrap items-center gap-x-2">
        {open === undefined
          ? <code className="font-mono text-code wrap-anywhere">{name}</code>
          : <Button type="button" variant="ghost" size="xs" wrap aria-expanded={open} busy={busy && "Loading…"} onClick={onTurn} className="-ml-2 justify-start text-link"><Arrow aria-hidden /><code className="font-mono text-code wrap-anywhere">{name}</code></Button>}
        <span className="text-muted-foreground">{kind}{!needed && ", optional"}{level > DEEPEST && `, level ${level + 1}`}</span>
      </div>
      {description && <p className="wrap-anywhere">{description}</p>}
      {choices && <p className="text-muted-foreground wrap-anywhere">One of: {choices.map((c, i) => <React.Fragment key={c}>{i > 0 && ", "}<code className="font-mono text-code">{c}</code></React.Fragment>)}</p>}
    </li>
  );
}

/** One value with all its fields, and its JSON schema for whoever needs it to the letter. */
export function ShapeView({ owner, schema, label, className }: { owner: ShapeOwner; schema: Schema; label: string; className?: string }) {
  const [raw, setRaw] = React.useState(false);
  const fields = fieldsOf(schema, owner.shapes);
  return (
    <div className={cn("grid min-w-0 gap-1", className)}>
      <Fields owner={owner} fields={fields} label={label} />
      <div><Button type="button" variant="link" className="px-0" aria-expanded={raw} onClick={() => setRaw(!raw)}>{raw ? "Hide the JSON schema" : "Show the JSON schema"}</Button></div>
      {raw && <CodeBlock title="JSON schema" text={schemaText(schema, owner.shapes)} />}
    </div>
  );
}
