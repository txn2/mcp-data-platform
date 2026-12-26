import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { toastWithUndo } from "@/api/changes";
import { againTables, changeTable, placeOf, type ScratchColumn, type ScratchDetail, type TableChange } from "@/api/tables/scratch";
import { COLUMN_TYPES, wrongColumn } from "@/components/tables/shape";
import { Button } from "@/components/ui/button";
import { CheckField, ListField } from "@/components/ui/choice-field";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextField } from "@/components/ui/text-field";
import { plural, sayCount } from "@/lib/values";
import { sayType } from "../words";
import { useSaveTable } from "./useSaveTable";

const FEW = 4;
const LONGEST = 128;
const KEEP = "keep";

interface Draft {
  header: boolean;
  columns: ScratchColumn[];
}

/** Said when it is wrong and not beside every field, of which there are eight. */
const wrongIn = (columns: ScratchColumn[], at: number, name: string) =>
  name.trim().length > LONGEST ? `A name can have up to ${LONGEST} characters. Take out ${name.trim().length - LONGEST}.` : wrongColumn(columns, at);

const same = (a: ScratchColumn[], b: ScratchColumn[]) => a.every((c, i) => c.name === b[i]!.name && c.type === b[i]!.type);

/** Only what is different goes to the server. */
function changeOf(t: ScratchDetail, { header, columns }: Draft): TableChange {
  return {
    ...(header !== t.header_line ? { header_line: header } : {}),
    ...(same(columns, t.declared_columns) ? {} : { columns: columns.map((c) => ({ ...c, name: c.name.trim() })) }),
  };
}

const draftOf = (t: ScratchDetail): Draft => ({ header: t.header_line, columns: t.declared_columns });

/** The draft goes on where the file still has as many columns. */
const fitting = (draft: Draft, t: ScratchDetail) => (draft.columns.length === t.declared_columns.length ? draft : { ...draft, columns: t.declared_columns });

/** Undoing gives back what the table was made with. Names and types that nobody gave go back to those of the file. */
const before = (t: ScratchDetail): TableChange => ({ header_line: t.header_line, columns: t.own_columns ? t.declared_columns : [] });

/** Other names or types for the columns of a CSV file. */
export function ColumnsSheet({ table, onClose }: { table: ScratchDetail; onClose: () => void }) {
  const qc = useQueryClient();
  const [typed, setDraft] = useState(() => draftOf(table));
  const { based: t, note, save, send: put } = useSaveTable(table, (theirs) => setDraft(draftOf(theirs)));
  const draft = fitting(typed, t);
  const change = changeOf(t, draft);
  const dirty = Object.keys(change).length > 0;
  const place = placeOf(save.error);
  const wrong = place.column === undefined ? -1 : draft.columns.findIndex((c) => c.name.trim() === place.column);
  const type = (at: number, part: Partial<ScratchColumn>) => {
    save.reset();
    setDraft((d) => ({ ...d, columns: fitting(d, t).columns.map((c, i) => (i === at ? { ...c, ...part } : c)) }));
  };
  const send = () => {
    if (!dirty) return onClose();
    put(change, (after) => {
      toastWithUndo("The columns are changed", () => changeTable(t.id, before(t), after.base_version), () => againTables(qc, t));
      onClose();
    });
  };
  const fields = { columns: draft.columns, put: type, forget: save.reset, wrong, says: save.error?.message ?? "", ofName: place.line === undefined };
  return (
    <Sheet
      open
      title="Change the columns"
      dirty={dirty}
      busy={save.isPending}
      onClose={onClose}
      onSubmit={send}
      failure={note || save.error && wrong < 0 && <><b>The table was not changed.</b> {save.error.message}</>}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" reason={note ? "Choose first which values to keep." : undefined} busy={save.isPending && "Making the table again…"}>Save</Button></>}
    >
      <p className="text-muted-foreground">The table is made again from the file. The file is not changed.</p>
      <Users table={t} />
      <CheckField label="The first line has the names of the columns" value={draft.header} onChange={(header) => setDraft({ ...draft, header })} />
      {draft.columns.length > FEW ? <OneColumn {...fields} was={t.declared_columns} /> : draft.columns.map((_, i) => <Column key={i} {...fields} at={i} />)}
    </Sheet>
  );
}

function Users({ table: { used_by: used } }: { table: ScratchDetail }) {
  const n = used.data.length;
  if (n === 0) return null;
  const every = used.data.every((u) => u.kind === "automation") ? "automation" : "item";
  return <Note tone="warn">{plural(n, every)} {n === 1 ? "uses" : "use"} this table. If you rename a column that {n === 1 ? "it uses, it stops" : "they use, they stop"} working.</Note>;
}

interface Fields {
  columns: ScratchColumn[];
  put: (at: number, part: Partial<ScratchColumn>) => void;
  /** Takes the refusal away. */
  forget: () => void;
  /** The column that the server refused, or -1, why, and whether its name was the reason. */
  wrong: number;
  says: string;
  ofName: boolean;
}

/** The refusal, beside the field that it is about. */
const errorsOf = ({ wrong, says, ofName }: Fields, at: number) => (wrong === at ? { name: ofName ? says : undefined, type: ofName ? undefined : says } : {});

function Column({ at, ...fields }: Fields & { at: number }) {
  const { columns, put } = fields;
  const { name, type } = columns[at]!;
  const errors = errorsOf(fields, at);
  return (
    <div className="grid items-start gap-3 sm:grid-cols-2">
      <TextField required label={`Column ${at + 1}, name`} missing="Give the column a name." value={name} error={errors.name} onChange={(v) => put(at, { name: v })} check={(v) => wrongIn(columns, at, v)} />
      <ListField required label={`Column ${at + 1}, type`} value={shortType(type)} error={errors.type} onChange={(v) => put(at, { type: v })} options={COLUMN_TYPES} />
    </div>
  );
}

/** The type as the list of types writes it: "varchar(20)" is Text. */
const shortType = (type: string) => COLUMN_TYPES.find((t) => t.label === sayType(type))?.value ?? type;

/** A table with many columns: one is chosen and changed at a time. */
function OneColumn({ was, ...fields }: Fields & { was: ScratchColumn[] }) {
  const { columns, wrong, forget } = fields;
  const [picked, setPicked] = useState<string | null>(null);
  const at = wrong >= 0 ? wrong : Number(picked ?? -1);
  const column = columns[at];
  const put = (part: Partial<ScratchColumn>) => {
    setPicked(String(at));
    fields.put(at, part);
  };
  const pick = (id: string | null) => {
    forget();
    setPicked(id);
  };
  const errors = errorsOf(fields, at);
  const changed = columns.filter((c, i) => !same([c], [was[i]!])).length;
  return (
    <>
      <PickOneField
        required
        label="Column"
        help={`This table has ${sayCount(columns.length)} columns. Choose the one to change.${changed > 0 ? ` ${plural(changed, "column")} changed so far.` : ""}`}
        value={at >= 0 ? String(at) : null}
        onChange={pick}
        source={{ word: ["column", "columns"], placeholder: "Search columns", items: columns.map((c, i) => ({ id: String(i), name: c.name || was[i]!.name, detail: sayType(c.type) })) }}
      />
      {column && (
        <div className="grid items-start gap-3 sm:grid-cols-2">
          <TextField label="New name" help="Leave it empty to keep the name." value={column.name === was[at]!.name ? "" : column.name} error={errors.name} onChange={(name) => put({ name: name || was[at]!.name })} check={(v) => wrongIn(columns, at, v)} />
          <ListField
            label="Type"
            value={column.type === was[at]!.type ? KEEP : shortType(column.type)}
            error={errors.type}
            onChange={(type) => put({ type: type === KEEP ? was[at]!.type : type })}
            options={[{ value: KEEP, label: "Keep the type" }, ...COLUMN_TYPES]}
          />
        </div>
      )}
    </>
  );
}
