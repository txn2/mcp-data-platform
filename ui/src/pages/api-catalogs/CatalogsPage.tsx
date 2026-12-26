import { useState } from "react";
import { Bell, BookOpen, Copy, Database, Plus, Trash2 } from "lucide-react";

import { useCatalogs, type Catalog } from "@/api/admin/hooks/apiCatalogs";
import { PageHeader } from "@/components/patterns/PageHeader";
import { Person } from "@/components/patterns/Person";
import { Button } from "@/components/ui/button";
import { ListPage, type ListColumn, type ListFilter, type ListRow } from "@/components/ui/list";
import { Note, Say } from "@/components/ui/say";
import { Status } from "@/components/ui/status";
import { Count, When } from "@/components/ui/values";
import { copyText } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { EMPTY_LIST } from "@/lib/list";
import { useListAddress } from "@/lib/useListAddress";
import { plural, sayWhen } from "@/lib/values";
import { AddCatalog } from "./AddCatalog";
import { DeleteCatalog } from "./DeleteCatalog";
import { FORMATS, pageOf, STATE_ORDER, STATES } from "./words";

type Navigate = (path: string, opts?: { replace?: boolean }) => void;

const sayConnections = ({ connections }: Catalog) => (connections.length > 2 ? plural(connections.length, "connection") : connections.map((c) => c.name).join(", ") || "Not used");

/** What state it is in, and what that asks for. */
function StateCell({ catalog }: { catalog: Catalog }) {
  const { word, tone, says } = STATES[catalog.state];
  return (
    <>
      <Status word={word} tone={tone} />
      {says && <span className="block truncate text-xs text-muted-foreground" title={says}>{says}</span>}
    </>
  );
}

const COLUMNS: ListColumn<Catalog>[] = [
  { id: "version", label: "Version", text: (c) => c.version || "None", width: 100, order: "text" },
  { id: "state", label: "Status", text: (c) => STATES[c.state].word, cell: (c) => <StateCell catalog={c} />, width: 300, order: "text" },
  { id: "operations", label: "Operations", text: (c) => (c.operations ? String(c.operations) : "None"), cell: (c) => (c.operations ? <Count n={c.operations} /> : "None"), width: 110, order: "amount", number: true },
  { id: "connections", label: "Connections", text: sayConnections, width: 200, order: "amount" },
  { id: "by", label: "Added by", text: (c) => (c.portal ? "Built in" : (c.added_by ?? "Unknown")), cell: (c) => (c.portal ? "Built in" : <Person email={c.added_by} />), width: 140, hidden: true },
  { id: "added", label: "Added", text: (c) => sayWhen(new Date(c.added_at)), cell: (c) => <When at={c.added_at} />, width: 120, order: "time", hidden: true },
];

const rowOf = (go: Navigate, onDelete: (c: Catalog) => void) => (c: Catalog): ListRow => ({
  id: c.id,
  name: c.name,
  href: inBase(pageOf(c.id)),
  onOpen: () => go(pageOf(c.id)),
  says: STATES[c.state].says,
  line: [
    <Status key="state" word={STATES[c.state].word} tone={STATES[c.state].tone} />,
    ...(c.version ? [`Version ${c.version.slice(0, 40)}`] : []),
    plural(c.operations, "operation"),
    c.connections.length ? plural(c.connections.length, "connection") : "Not used",
  ],
  actions: [[{ id: "id", label: "Copy ID", icon: Copy, onSelect: () => copyText(c.id, "The ID") }]],
  destructive: c.portal ? undefined : [{ id: "delete", label: "Delete…", icon: Trash2, onSelect: () => onDelete(c) }],
});

const filtersOf = (list: ReturnType<typeof useCatalogs>): ListFilter[] => [
  { id: "state", label: "Status", options: list.choices("state", (v) => STATES[v as Catalog["state"]]?.word).map((o) => ({ ...o, help: STATES[o.value as Catalog["state"]]?.says })).sort((a, b) => STATE_ORDER.indexOf(a.value) - STATE_ORDER.indexOf(b.value)) },
  { id: "format", label: "Format", options: list.choices("format", (v) => FORMATS[v as keyof typeof FORMATS]) },
  { id: "used", label: "Not used", kind: "only", options: list.choices("used").filter((o) => o.value === "no") },
];

const NO_STORE = 404;

/** The catalogs of API descriptions that connections use (#3457). */
export function CatalogsPage({ currentPath, onNavigate }: { currentPath: string; onNavigate: Navigate }) {
  const [state, onState] = useListAddress(currentPath, onNavigate);
  const list = useCatalogs(state);
  const [adding, setAdding] = useState(false);
  const [deleting, setDeleting] = useState<Catalog | null>(null);
  if ((list.query.error as { status?: number } | null)?.status === NO_STORE) return <NoDatabase />;
  const added = () => {
    setAdding(false);
    onState(EMPTY_LIST);
  };
  return (
    <>
      <ListPage
        {...list}
        title="API catalogs"
        nouns={["catalog", "catalogs"]}
        icon={BookOpen}
        intro="A catalog contains the descriptions of an API. Connections use it to offer the operations of the API. Several connections can share a catalog."
        state={state}
        onState={onState}
        startSort={{ key: "state", dir: "asc" }}
        nameLabel="API"
        ranked={false}
        columns={COLUMNS}
        rowOf={rowOf(onNavigate, setDeleting)}
        wraps
        filters={filtersOf(list)}
        searchLabel="Search APIs and connections"
        action={<Button type="button" onClick={() => setAdding(true)}><Plus aria-hidden />Add API</Button>}
        more={[[{ id: "told", label: "Alert recipients for API changes", hint: "Opens Settings", icon: Bell, onSelect: () => onNavigate("/admin/settings/api-changes") }]]}
        notes={list.query.data?.by_meaning === false && <Note tone="warn" title="Search finds operations only by exact words.">To turn on search by meaning, set <code className="font-mono text-code">memory.embedding.provider</code> in the configuration file.</Note>}
        emptyTitle="No API catalogs yet"
        empty="Add an API, then choose its catalog in a connection. People and assistants can then find its operations."
      />
      {adding && <AddCatalog onClose={() => setAdding(false)} onAdded={added} />}
      {deleting && (
        <DeleteCatalog
          catalog={deleting}
          onClose={() => setDeleting(null)}
          onDeleted={() => setDeleting(null)}
          first={{ say: ["Choose another catalog in the connection first", "Choose another catalog in the connections first"], label: "Open catalog", onPress: () => onNavigate(pageOf(deleting.id)) }}
        />
      )}
    </>
  );
}

function NoDatabase() {
  return (
    <>
      <PageHeader title="API catalogs" />
      <Say icon={Database} title="API catalogs need a database">This server has no database. Ask the server administrator to set one up.</Say>
    </>
  );
}

