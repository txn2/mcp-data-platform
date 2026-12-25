import { Download, FileCode, Library, Plug } from "lucide-react";

import { descriptionPath, useDescription, useDescriptions, type ApiDescription } from "@/api/admin/hooks/catalogDocuments";
import { Button } from "@/components/ui/button";
import { ListPage, type ListColumn, type ListRow } from "@/components/ui/list";
import { openHere } from "@/components/ui/list-name";
import { Gap, When } from "@/components/ui/values";
import { formatBytes } from "@/lib/format";
import { inBase } from "@/lib/inApp";
import { useListAddress } from "@/lib/useListAddress";
import { sayWhen } from "@/lib/values";
import { apiCatalogPath, connectionPath, tabPath } from "../address";
import { CatalogTabs, type CatalogPartProps } from "../CatalogTabs";
import { useSaving } from "../useSaving";
import { DescriptionSheet } from "./DescriptionSheet";
import { formatWord, sayChanges, STATES } from "./words";

const GONE: Record<string, string> = { missing: "Not found by the last scan", connection_deleted: "This connection was deleted" };

const COLUMNS: ListColumn<ApiDescription>[] = [
  {
    id: "connection", label: "Connection", text: (d) => d.connection, width: 190, order: "text",
    cell: (d) => <span className="block min-w-0"><span title={d.connection} className="block truncate">{d.connection}</span>{GONE[d.state] && <span className="block truncate text-xs text-muted-foreground">{GONE[d.state]}</span>}</span>,
  },
  { id: "format", label: "Format", text: (d) => formatWord(d.format), width: 130 },
  { id: "size", label: "Size", text: (d) => formatBytes(d.size_bytes), width: 90, order: "amount", number: true },
  { id: "changes", label: "Changes seen", text: sayChanges, cell: (d) => (d.changes ? sayChanges(d) : <Gap kind="none" />), width: 116, order: "amount" },
  { id: "changed", label: "Last change", text: (d) => sayWhen(new Date(d.updated_at)), cell: (d) => <When at={d.updated_at} />, width: 116, order: "time" },
];

const AFTER: Record<string, string> = { missing: ", not found by the last scan", connection_deleted: ", deleted" };

/** The descriptions of APIs that the scans keep (#3455). */
export function DescriptionsPage({ currentPath, onNavigate }: CatalogPartProps) {
  const [state, onState, open] = useListAddress(currentPath, onNavigate);
  const list = useDescriptions(state);
  const one = useDescription(state, open, list);
  const file = useSaving();
  const scans = tabPath("scans");

  const rowOf = (d: ApiDescription): ListRow => {
    const { api_catalog: catalog } = d;
    return {
      id: d.id,
      name: d.filename,
      href: open.href(d.id),
      onOpen: () => open.onOpen(d.id),
      line: [`${d.connection}${AFTER[d.state] ?? ""}`, formatWord(d.format), formatBytes(d.size_bytes), <span key="when">{d.changes > 0 ? "Changed" : "Added"} <When at={d.updated_at} /></span>],
      only: [{ filter: "connection", value: `${d.connection_kind}/${d.connection}`, label: "Only this connection", icon: Plug }],
      actions: [
        [{ id: "download", label: "Download", icon: Download, onSelect: () => file.save(descriptionPath(d), d.filename) }],
        [
          { id: "connection", label: "Open the connection", icon: Plug, reason: d.state === "connection_deleted" ? "The connection was deleted" : undefined, onSelect: () => onNavigate(connectionPath(d.connection_kind, d.connection)) },
          ...(catalog ? [{ id: "catalog", label: "Open the API catalog", icon: Library, onSelect: () => onNavigate(apiCatalogPath(catalog)) }] : []),
        ],
      ],
    };
  };

  return (
    <CatalogTabs tab="descriptions" onNavigate={onNavigate}>
      <ListPage
        {...list}
        within="bar"
        title="API descriptions"
        holds="The API descriptions"
        nouns={["API description", "API descriptions"]}
        icon={FileCode}
        intro={list.load !== "loading" && "A scan keeps a copy of the OpenAPI files and GraphQL schemas of your connections. Assistants can read them if they may use the connection."}
        state={state}
        onState={onState}
        startSort={{ key: "connection", dir: "asc" }}
        nameLabel="File"
        ranked={false}
        columns={COLUMNS}
        rowOf={rowOf}
        open={open.id}
        wraps
        filters={[
          { id: "connection", label: "Connection", options: list.choices("connection") },
          { id: "format", label: "Format", options: list.choices("format", formatWord) },
          { id: "state", label: "No longer read", options: list.choices("state", (v) => STATES[v]) },
        ]}
        searchLabel="Search files and connections"
        empty={
          <>
            <p>After an API or a GraphQL connection was scanned, its description is kept here.</p>
            <p className="mt-3"><Button asChild variant="outline"><a href={inBase(scans)} onClick={openHere(() => onNavigate(scans))}>Open Scans</a></Button></p>
          </>
        }
      />
      {open.id && <DescriptionSheet {...one} id={open.id} onNavigate={onNavigate} />}
    </CatalogTabs>
  );
}
