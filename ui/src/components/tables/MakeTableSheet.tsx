import { useState } from "react";
import { FileText, LayoutGrid } from "lucide-react";

import { TableApiError } from "@/api/tables/hooks";
import { useFirstLines, useMakeTable, useNameAvailable, useTablePlaces, type FirstLines, type TableWanted } from "@/api/tables/make";
import { findTableFiles, type TableFile } from "@/api/tables/scratch";
import { CSV_NEEDS_REPAIR, type TableRegistration, type TableSourceKind } from "@/api/tables/types";
import { Button } from "@/components/ui/button";
import { CheckField, ListField, RadioField } from "@/components/ui/choice-field";
import { PickOneField } from "@/components/ui/picker";
import { LoadingRows, NotLoaded, Note } from "@/components/ui/say";
import { Scrolls } from "@/components/ui/scrolls";
import { Sheet } from "@/components/ui/sheet";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { TextField } from "@/components/ui/text-field";
import { formatBytes } from "@/lib/format";
import type { PickItem } from "@/lib/picker";
import { toast } from "@/lib/toast";
import { useDebounced } from "@/lib/useDebounced";
import { COLUMN_TYPES, columnsOf, suggestedName, wrongColumn, wrongName, type NamedColumn } from "./shape";

/** What a table is made from. Its name gives the table a first name. */
interface From {
  kind: TableSourceKind;
  id: string;
  name: string;
}

type Props = {
  /** "file", "asset" */
  noun?: string;
  onClose: () => void;
  /** The table it made, for a page that opens it. */
  onMade?: (id: string) => void;
} & (From | { kind?: undefined; id?: undefined; name?: undefined });

interface Draft {
  connection: string | null;
  /** null until one is typed: the name of the file suggests it. */
  name: string | null;
  header: boolean;
  own: NamedColumn[] | null;
  follow: "newest" | "this";
}

/** The first lines as the table will show them. */
function Lines({ records, header }: { records: string[][]; header: boolean }) {
  const [first = []] = records;
  const names = header ? first : first.map((_, i) => `Column ${i + 1}`);
  const rows = (header ? records.slice(1) : records).slice(0, 3);
  return (
    <Scrolls label="The first lines" className="shrink-0 rounded-md border">
      <Table data-grid>
        <TableHeader><TableRow>{names.map((n, i) => <TableHead key={i} scope="col">{n}</TableHead>)}</TableRow></TableHeader>
        <TableBody>{rows.map((row, r) => <TableRow key={r}>{first.map((_, i) => <TableCell key={i}>{row[i]}</TableCell>)}</TableRow>)}</TableBody>
      </Table>
    </Scrolls>
  );
}

function Columns({ columns, onChange }: { columns: NamedColumn[]; onChange: (columns: NamedColumn[]) => void }) {
  const put = (at: number, part: Partial<NamedColumn>) => onChange(columns.map((c, i) => (i === at ? { ...c, ...part } : c)));
  return columns.map((c, i) => (
    // The columns stay in the order of the file, so their place names them.
    <div key={i} className="grid items-start gap-3 sm:grid-cols-2">
      <TextField required label={`Column ${i + 1}, name`} missing="Give the column a name." max={128} value={c.name} onChange={(name) => put(i, { name })} check={() => wrongColumn(columns, i)} />
      <ListField required label={`Column ${i + 1}, type`} value={c.type} onChange={(type) => put(i, { type })} options={COLUMN_TYPES} />
    </div>
  ));
}

type Named = Omit<Draft, "name"> & { name: string };

function useName(draft: Named) {
  const name = useDebounced(draft.name.trim(), 300);
  const ask = draft.connection && !wrongName(name) ? name : "";
  const { data } = useNameAvailable(draft.connection ?? "", ask);
  if (!data || ask !== draft.name.trim()) return { taken: "", says: undefined };
  if (!data.available) return { taken: data.reason ?? "This name is taken.", says: undefined };
  return { taken: "", says: <>Full table name: <span className="font-mono break-all">{data.full_name}</span>. {data.replaces ? "You have a table with this name. It will be replaced." : "This name is available."}</> };
}

/** With one connection that can hold a table there is nothing to choose. */
function onlyOne(places: { name: string; reason?: string }[] = []): string | null {
  const able = places.filter((p) => !p.reason);
  return able.length === 1 ? able[0]!.name : null;
}

const sayMade = ({ table, state }: TableRegistration) => toast({ text: state === "converting" ? `“${table}” is being made` : `“${table}” is ready for questions` });

const NO_FILE: From = { kind: "resource", id: "", name: "" };

/** What is filled in, and sending it. */
function useMaking(from: From, { onClose, onMade }: Pick<Props, "onClose" | "onMade">) {
  const [draft, setDraft] = useState<Draft>({ connection: null, name: null, header: true, own: null, follow: "newest" });
  const [dirty, setDirty] = useState(false);
  const make = useMakeTable(from.kind, from.id);
  const places = useTablePlaces();
  const set = (part: Partial<Draft>) => {
    setDirty(true);
    setDraft((d) => ({ ...d, ...part }));
  };
  const suggested = from.id ? suggestedName(from.name) : "";
  const named: Named = { ...draft, connection: draft.connection ?? onlyOne(places.data), name: draft.name ?? suggested };
  const send = (repair?: boolean) =>
    make.mutate(wantedOf(named, repair), {
      onSuccess: (made) => {
        sayMade(made);
        onClose();
        onMade?.(made.id);
      },
    });
  return { named, dirty, set, make, places, send };
}

/** Makes a table that people and assistants query with SQL. The file stays as it is. Without one, it is chosen first. */
export function MakeTableSheet({ kind, id, name, noun = "file", ...then }: Props) {
  const [chosen, setChosen] = useState<From | null>(null);
  const from = kind ? { kind, id, name } : (chosen ?? NO_FILE);
  const first = useFirstLines(from.kind, from.id);
  const { named, dirty, set, make, places, send } = useMaking(from, then);
  const choose = (file: From | null) => {
    make.reset();
    setChosen(file);
    // The columns are those of the file before.
    set({ own: null, header: true });
  };
  const says = kind
    ? { title: `Make a table from this ${noun}`, intro: "People and assistants can query the table with SQL." }
    : { title: "Make a table from a file", intro: "People and assistants can then ask questions about the file, also together with other data." };
  const look = <FirstLook first={first} noun={noun} draft={named} set={set} />;
  return (
    <Sheet
      open
      onClose={then.onClose}
      dirty={dirty}
      busy={make.isPending}
      title={says.title}
      onSubmit={() => send()}
      failure={make.error && <Failure error={make.error} noun={noun} onRepair={() => send(true)} />}
      footer={<><Button type="button" variant="outline" onClick={then.onClose}>Cancel</Button><Button type="submit" busy={make.isPending && "Reading the file…"} reason={first.isLoading && "The file is being read."}>Make the table</Button></>}
    >
      <p className="text-muted-foreground">{says.intro} The {noun} is not changed.</p>
      {!kind && <><FileField value={chosen} onChange={choose} />{look}</>}
      <Place value={named.connection} onChange={(c) => set({ connection: c })} places={places} />
      <NameField draft={named} onChange={(n) => set({ name: n })} />
      {kind && look}
      <RadioField
        required
        label={`When the ${noun} changes`}
        value={named.follow}
        onChange={(follow) => set({ follow })}
        options={[{ value: "newest", label: "The table always has the newest version" }, { value: "this", label: "The table keeps this version" }]}
      />
    </Sheet>
  );
}

function FirstLook({ first, ...shape }: { first: ReturnType<typeof useFirstLines>; noun: string; draft: Named; set: (part: Partial<Draft>) => void }) {
  if (first.isError) return <NotLoaded small what="The first lines of the file" onRetry={() => void first.refetch()} />;
  if (first.isLoading) return <LoadingRows rows={3} />;
  return first.data ? <Shape first={first.data} {...shape} /> : null;
}

const wantedOf = (draft: Named, repair?: boolean): TableWanted => ({
  connection: draft.connection!,
  table_name: draft.name.trim(),
  header: draft.header ? undefined : false,
  columns: draft.own?.map((c) => `${c.name.trim()} ${c.type}`),
  follow: draft.follow === "newest",
  repair,
});

const itemOf = ({ kind, id, name, file_name, size_bytes, reason }: TableFile): PickItem => ({
  id: `${kind}:${id}`,
  name,
  words: file_name,
  detail: `${kind === "asset" ? "Asset" : "Resource"}, ${formatBytes(size_bytes)}`,
  icon: kind === "asset" ? LayoutGrid : FileText,
  reason,
});

function fromItem(item: PickItem | null): From | null {
  const [kind, ...id] = item?.id.split(":") ?? [];
  return item && (kind === "asset" || kind === "resource") ? { kind, id: id.join(":"), name: item.name } : null;
}

function FileField({ value, onChange }: { value: From | null; onChange: (file: From | null) => void }) {
  return (
    <PickOneField
      required
      label="File"
      help="A CSV, JSON lines or Parquet file from Resources or Assets."
      value={value && `${value.kind}:${value.id}`}
      onChange={(_, item) => onChange(fromItem(item))}
      source={{
        word: ["file", "files"],
        placeholder: "Search resources and assets",
        search: (text, signal) => findTableFiles(text, signal).then(({ items, more }) => ({ items: items.map(itemOf), total: more ? undefined : items.length })),
        whenEmpty: "Upload the file to Resources first.",
      }}
    />
  );
}

function Place({ value, onChange, places }: { value: string | null; onChange: (v: string | null) => void; places: ReturnType<typeof useTablePlaces> }) {
  return (
    <PickOneField
      required
      label="Connection"
      value={value}
      onChange={onChange}
      source={{
        word: ["connection", "connections"],
        placeholder: "Search connections",
        items: places.data?.map((p) => ({ id: p.name, name: p.name, detail: p.reason ? undefined : "Everyone with this connection can read the table", reason: p.reason })),
        loading: places.isPending,
        failed: places.isError,
        onRetry: () => void places.refetch(),
        whenEmpty: "You have no connection that can hold tables.",
      }}
    />
  );
}

function NameField({ draft, onChange }: { draft: Named; onChange: (name: string) => void }) {
  const { taken, says } = useName(draft);
  return <TextField required label="Name of the table" missing="Give the table a name." code max={96} value={draft.name} onChange={onChange} help={says} check={(v) => wrongName(v) || taken} />;
}

function Shape({ first, noun, draft, set }: { first: FirstLines; noun: string; draft: Named; set: (part: Partial<Draft>) => void }) {
  const records = first.records ?? [];
  if (first.problem) return <Note tone="warn" title={`The ${noun} could not be read to its end.`}>{first.problem}</Note>;
  if (first.format !== "csv" || records.length === 0) return null;
  const [names = []] = records;
  const likeData = draft.header && names.some((n) => /^-?\d+([.,]\d+)?$/.test(n.trim()));
  const turn = (header: boolean) => set({ header, own: draft.own && columnsOf(records, header) });
  return (
    <>
      <CheckField label="The first line has the names of the columns" value={draft.header} onChange={turn} />
      <Lines records={records} header={draft.header} />
      {likeData && <p className="text-muted-foreground">The first line looks like data, not like names.</p>}
      <CheckField
        label="Change names or types of the columns"
        help={draft.own ? "The types are the ones that the first values look like." : "Without this, every column is text."}
        value={draft.own !== null}
        onChange={(on) => set({ own: on ? columnsOf(records, draft.header) : null })}
      />
      {draft.own && <Columns columns={draft.own} onChange={(own) => set({ own })} />}
    </>
  );
}

/** Some files can be read once a corrected version is saved, and that is offered. */
function Failure({ error, noun, onRepair }: { error: Error; noun: string; onRepair: () => void }) {
  const canRepair = error instanceof TableApiError && error.type === CSV_NEEDS_REPAIR;
  return (
    <>
      <b>The table was not made.</b> {error.message}
      {canRepair && <div><Button type="button" variant="link" className="px-0" onClick={onRepair}>Save a corrected version and make the table</Button> <span className="text-muted-foreground">The {noun} as it is now stays in its versions.</span></div>}
    </>
  );
}
