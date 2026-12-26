import { Columns3, Copy, Plug, Table2, Waypoints } from "lucide-react";

import { useCatalogTables, type CatalogRow } from "@/api/portal/hooks/catalogTables";
import { useListViews } from "@/api/portal/hooks/listViews";
import { Button } from "@/components/ui/button";
import type { Action } from "@/components/ui/action-menu";
import { ListPage, type ListColumn, type ListRow } from "@/components/ui/list";
import type { ListView } from "@/components/ui/list-views";
import { Gap } from "@/components/ui/values";
import { copyText } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { EMPTY_LIST } from "@/lib/list";
import { markdownToPlainText } from "@/lib/markdownText";
import { useListAddress } from "@/lib/useListAddress";
import { plural, sayCount } from "@/lib/values";
import { useAuthStore } from "@/stores/auth";
import { graphPath } from "../graph/address";
import { short } from "../insights/words";
import { CatalogFrame } from "../parts/CatalogFrame";
import { columnPath, isOperation, schemaOf, thingPath, typeWord, TYPES } from "../parts/catalogPlaces";
import type { KnowledgePageProps } from "../parts/KnowledgeFrame";

const NOTHING = "Nothing written yet";
const LINE = 110;

const READY: ListView[] = [
  { id: "undescribed", name: NOTHING, look: { ...EMPTY_LIST, filters: { description: ["nothing"] } } },
  { id: "nobody", name: "Nobody looks after it", look: { ...EMPTY_LIST, filters: { owner: [""] } } },
];

const DESCRIBED: Record<string, string> = { written: "Written", nothing: NOTHING };

export const isTable = (row: Pick<CatalogRow, "type">) => !isOperation(row.type);
export const pictureOf = (type: string) => (isOperation(type) ? Plug : Table2);

const saysWhat = (r: CatalogRow) => markdownToPlainText(r.description).trim() || NOTHING;
const saysTags = ({ tags }: CatalogRow) => (tags.length > 1 ? `${short(tags[0]!, 24)}, ${sayCount(tags.length - 1)} more` : (tags[0] ?? "None"));
const describedOf = (r: CatalogRow) => (isTable(r) ? `${sayCount(r.columns_described)} of ${sayCount(r.columns)}` : "Has none");

/** Where a table is: its connection and schema, or the address of an operation. */
const COLUMNS_SHOWN = 3;

function whereOf(r: CatalogRow): string {
  const inside = isTable(r) ? schemaOf(r.path, r.type) : r.path;
  return inside ? `${r.connection} › ${inside}` : r.connection;
}

/** The schema stays whole, because it is what tells two rows apart. A long connection is cut before it. */
function Where({ row }: { row: CatalogRow }) {
  const text = whereOf(row);
  const end = isTable(row) ? text.slice(Math.max(text.lastIndexOf("."), text.lastIndexOf(" ")) + 1) : "";
  if (!end) return <bdi>{text}</bdi>;
  return <span title={text} className="flex min-w-0 whitespace-pre"><bdi className="truncate">{text.slice(0, -end.length)}</bdi><bdi className="min-w-0 shrink-0 max-w-full truncate">{end}</bdi></span>;
}

const quiet = (text: string, nothing: string) => (text === nothing ? <Gap kind="none">{text}</Gap> : <bdi>{text}</bdi>);

function useColumns(nameOf: (email: string) => string): ListColumn<CatalogRow>[] {
  const owners = ({ owners: all }: CatalogRow) => (all.length > 1 ? `${nameOf(all[0]!.owner)} and ${all.length - 1} more` : all[0] ? nameOf(all[0].owner) : "Nobody");
  return [
    { id: "what", label: "What it holds", text: saysWhat, cell: (r) => quiet(saysWhat(r), NOTHING), width: 240 },
    { id: "where", label: "Where", text: whereOf, cell: (r) => <Where row={r} />, width: 220, order: "text" },
    { id: "tags", label: "Tags", text: saysTags, cell: (r) => quiet(saysTags(r), "None"), width: 140 },
    { id: "domain", label: "Domain", text: (r) => r.domain_name ?? "None", cell: (r) => quiet(r.domain_name ?? "None", "None"), width: 96, order: "text" },
    { id: "owners", label: "Looked after by", text: owners, cell: (r) => quiet(owners(r), "Nobody"), width: 150, hidden: true },
    { id: "undescribed", label: "Columns described", text: describedOf, cell: (r) => quiet(describedOf(r), "Has none"), width: 130, order: "amount", hidden: true },
  ];
}

/** "Found in the columns refund_day, refunded_by and 4 more" */
function sayFoundIn({ found_columns: found = [], found_columns_total: all = found.length }: CatalogRow): string {
  if (found.length === 0) return "";
  const names = found.slice(0, COLUMNS_SHOWN).map((c) => short(c.name, 40));
  const more = all - names.length;
  const last = more > 0 ? `${more} more` : names.length > 1 && names.pop();
  return `Found in the ${all === 1 ? "column" : "columns"} ${names.join(", ")}${last ? ` and ${last}` : ""}`;
}

function Gone({ row }: { row: CatalogRow }) {
  if (row.removed_at) return <Gap kind="none">No longer found</Gap>;
  if (!row.same_name) return null;
  return <span className="text-xs text-muted-foreground">in {short(whereOf(row), 60)}</span>;
}

/** The facts under the name on a phone. */
function lineOf(r: CatalogRow) {
  const tags = r.tags.length > 1 ? [`${short(r.tags[0]!, 30)} and ${plural(r.tags.length - 1, "more tag")}`] : r.tags;
  return [...(r.removed_at ? ["No longer found"] : []), short(saysWhat(r), LINE), ...(r.found_columns?.length ? [sayFoundIn(r)] : []), whereOf(r), ...tags, ...(r.owners.length ? [] : ["nobody looks after it"])];
}

const columnsFound = (row: CatalogRow, onNavigate: KnowledgePageProps["onNavigate"]): Action[] =>
  (row.found_columns ?? []).slice(0, COLUMNS_SHOWN).map((c) => ({ id: c.reference, label: `Open the column ${short(c.name, 40)}`, hint: c.description && short(c.description, LINE), icon: Columns3, onSelect: () => onNavigate(columnPath(row.reference, c.name)) }));

/** What an empty catalog says, which depends on who can fill it. */
function useEmpty(onNavigate: KnowledgePageProps["onNavigate"]) {
  const admin = useAuthStore((s) => s.isAdmin());
  const what = "The catalog lists the tables, columns and API operations of your connections.";
  if (!admin) return { empty: `${what} An administrator has to run a catalog scan first.` };
  return { empty: <><p>{what} Run a catalog scan to add them.</p><Button type="button" className="mt-3" onClick={() => onNavigate("/admin/catalog")}>Open the catalog scan</Button></> };
}

/** Every table and API operation the reader can open (#3342). */
export function TablesPage({ currentPath, onNavigate }: KnowledgePageProps) {
  const [state, onState] = useListAddress(currentPath, onNavigate);
  const list = useCatalogTables(state);
  const views = useListViews("catalog-tables", READY);
  const columns = useColumns(list.nameOf);
  const { empty } = useEmpty(onNavigate);
  const none = (word: string) => (value: string) => (value === "" ? word : undefined);

  const rowOf = (row: CatalogRow): ListRow => {
    const path = thingPath(row.reference, state);
    const Icon = pictureOf(row.type);
    return {
      id: row.reference,
      name: row.name,
      href: inBase(path),
      onOpen: () => onNavigate(path),
      mark: <Icon aria-hidden className="size-4 shrink-0 text-muted-foreground" />,
      after: <Gone row={row} />,
      under: sayFoundIn(row) || undefined,
      line: lineOf(row),
      actions: [[
        { id: "name", label: isTable(row) ? "Copy the name for a query" : "Copy the address", icon: Copy, onSelect: () => copyText(row.path, isTable(row) ? "The name" : "The address") },
        { id: "graph", label: "See how it is connected", icon: Waypoints, onSelect: () => onNavigate(graphPath(row.reference)) },
      ], columnsFound(row, onNavigate)].filter((group) => group.length > 0),
    };
  };

  return (
    <CatalogFrame part="tables" onNavigate={onNavigate}>
      <ListPage
        {...list}
        within="tab"
        title="Tables"
        holds="The tables and operations"
        nouns={["table or operation", "tables and operations"]}
        icon={Table2}
        state={state}
        onState={onState}
        startSort={{ key: "name", dir: "asc" }}
        columns={columns}
        rowOf={rowOf}
        wraps
        filters={[
          { id: "connection", label: "Connection", options: list.choices("connection") },
          { id: "tag", label: "Tag", options: list.choices("tag", none("No tag")) },
          { id: "domain", label: "Domain", options: list.choices("domain", none("No domain")) },
          { id: "owner", label: "Looked after by", options: list.choices("owner", none("Nobody")) },
          { id: "description", label: "Description", options: list.choices("description", (v) => DESCRIBED[v]) },
          { id: "kind", label: "Kind", options: list.choices("kind", typeWord).map((o) => ({ ...o, help: TYPES[o.value]?.help })) },
          { id: "found", label: "No longer found", kind: "only", options: list.choices("found").filter((o) => o.value === "no") },
        ]}
        searchLabel="Search names and descriptions"
        views={views}
        emptyTitle="The catalog is empty"
        empty={empty}
      />
    </CatalogFrame>
  );
}

