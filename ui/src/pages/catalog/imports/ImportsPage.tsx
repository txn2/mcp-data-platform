import { useEffect, useRef, useState } from "react";
import { Download } from "lucide-react";

import { importsFile, skippedPath, useImport, useImports, type DataHubImport, type ImportStatus } from "@/api/admin/hooks/catalogImports";
import { Button } from "@/components/ui/button";
import { ListPage, type ListColumn, type ListRow } from "@/components/ui/list";
import { Note } from "@/components/ui/say";
import { Status } from "@/components/ui/status";
import { Gap, When } from "@/components/ui/values";
import { toast } from "@/lib/toast";
import { useListAddress } from "@/lib/useListAddress";
import { plural, sayNumber, sayWhen } from "@/lib/values";
import { CatalogTabs, type CatalogPartProps } from "../CatalogTabs";
import { fileOfToday, useSaving } from "../useSaving";
import { quoted, short } from "../words";
import { ImportForm } from "./ImportForm";
import { ImportSheet } from "./ImportSheet";
import { bare, byPortal, PORTAL, progressOf, skippedName, STATUS, STEPS } from "./words";

type List = ReturnType<typeof useImports>;

const LONG = 240;
const isOn = (r: DataHubImport) => r.status === "running";

function Went({ of }: { of: DataHubImport }) {
  const { word, tone } = STATUS[of.status];
  const more = isOn(of) ? STEPS[progressOf(of).at] : of.status === "failed" && of.error;
  return (
    <span className="block min-w-0">
      <Status word={word} tone={tone} />
      {more && <span title={short(more, LONG)} className="line-clamp-2 text-xs whitespace-normal text-muted-foreground wrap-anywhere">{short(more, LONG)}</span>}
    </span>
  );
}

/** What a phone shows under the address: what came of it, and the numbers below that. */
function PhoneLine({ of: r, by: who }: { of: DataHubImport; by: string }) {
  return (
    <span className="grid gap-0.5">
      <Went of={r} />
      <span><When at={r.started_at} /> · {who}{r.report && ` · ${plural(r.report.aspects_written, "detail")} written · ${sayNumber(r.not_imported)} not imported`}</span>
    </span>
  );
}

const by = (r: DataHubImport, list: List) => (byPortal(r.started_by) ? PORTAL : list.nameOf(r.started_by));

function columnsOf(list: List): ListColumn<DataHubImport>[] {
  const number = (of: (r: DataHubImport) => number) => ({
    text: (r: DataHubImport) => (r.report ? sayNumber(of(r)) : "Not known"),
    cell: (r: DataHubImport) => (r.report ? sayNumber(of(r)) : <Gap kind="unknown" />),
    order: "amount" as const,
    number: true,
  });
  return [
    { id: "started", label: "Started", text: (r) => sayWhen(new Date(r.started_at)), cell: (r) => <When at={r.started_at} />, width: 116, order: "time" },
    { id: "status", label: "Result", text: (r) => `${STATUS[r.status].word} ${(r.error ?? "").slice(0, 50)}`, cell: (r) => <Went of={r} />, width: 230 },
    { id: "written", label: "Details written", ...number((r) => r.report!.aspects_written), width: 124 },
    { id: "not_imported", label: "Not imported", ...number((r) => r.not_imported), width: 116 },
    { id: "by", label: "Started by", text: (r) => by(r, list), width: 130 },
  ];
}

/** What becomes of the DataHub in the configuration. */
function OfConfigured({ list }: { list: List }) {
  const answer = list.query.data;
  if (!answer?.configured) return null;
  const name = <bdi className="wrap-anywhere">{bare(answer.configured)}</bdi>;
  if (answer.configured_imported) return <p className="text-muted-foreground">The DataHub in the configuration of this portal is {name}. It was imported. The portal does not import it again by itself.</p>;
  if (answer.items.some(isOn)) return null;
  return <Note><b>{name} is in the configuration of this portal.</b> The portal imports it by itself after the next scan of the connections. You can also start now.</Note>;
}

const ENDS: Partial<Record<ImportStatus, string>> = { finished: "is finished", failed: "failed", stopped: "was stopped", interrupted: "was interrupted" };

/** Says that an import has ended that was seen running, unless its panel is open and says so itself. */
function useEnds(rows: DataHubImport[], open: string | null) {
  const running = useRef(new Set<string>());
  useEffect(() => {
    for (const r of rows) {
      if (isOn(r)) running.current.add(r.id);
      else if (running.current.delete(r.id) && r.id !== open) toast({ text: `The import from ${quoted(bare(r.source_url))} ${ENDS[r.status]}` });
    }
  }, [rows, open]);
}

type Asked = { like?: DataHubImport } | null;

/** Imports from DataHub into the catalog (#3456). */
export function ImportsPage({ currentPath, onNavigate }: CatalogPartProps) {
  const [state, onState, open] = useListAddress(currentPath, onNavigate);
  const list = useImports(state);
  const one = useImport(state, open, list);
  const [asked, setAsked] = useState<Asked>(null);
  const file = useSaving();
  useEnds(list.rows, open.id);
  const running = list.rows.some(isOn);

  const rowOf = (r: DataHubImport): ListRow => ({
    id: r.id,
    name: bare(r.source_url),
    href: open.href(r.id),
    onOpen: () => open.onOpen(r.id),
    line: [<PhoneLine key="line" of={r} by={by(r, list)} />],
    actions: [[
      { id: "again", label: "Import again…", icon: Download, reason: running ? "Another import is running" : undefined, onSelect: () => setAsked({ like: r }) },
      ...(r.not_imported > 0 ? [{ id: "skipped", label: "Download what was not imported", icon: Download, onSelect: () => file.save(skippedPath(r.id), skippedName(r)) }] : []),
    ]],
  });

  return (
    <CatalogTabs tab="import" onNavigate={onNavigate}>
      <ListPage
        {...list}
        within="bar"
        title="Imports"
        holds="The imports"
        nouns={["import", "imports"]}
        icon={Download}
        state={state}
        onState={onState}
        startSort={{ key: "started", dir: "desc" }}
        nameLabel="DataHub"
        ranked={false}
        columns={columnsOf(list)}
        rowOf={rowOf}
        open={open.id}
        wraps
        action={<Button type="button" reason={running && "An import is running. Only one can run at a time."} onClick={() => setAsked({})}><Download aria-hidden />Import from DataHub…</Button>}
        filters={[
          { id: "status", label: "Result", options: list.choices("status", (v) => STATUS[v as ImportStatus]?.word).map((o) => ({ ...o, help: STATUS[o.value as ImportStatus]?.help })) },
          { id: "started_by", label: "Started by", options: list.choices("started_by", (v) => (byPortal(v) ? PORTAL : undefined)) },
          { id: "started", label: "Started", kind: "days", options: list.choices("started") },
        ]}
        searchLabel="Search imports"
        more={list.total ? [[{ id: "file", label: "Download this list", hint: "A CSV file with every row of it", icon: Download, onSelect: () => file.save(importsFile(state), fileOfToday("catalog-imports")) }]] : undefined}
        notes={<OfConfigured list={list} />}
        emptyTitle="Nothing has been imported yet"
        empty="If your organization uses DataHub, its descriptions, tags, owners and glossary can be copied into this catalog."
      />
      {open.id && <ImportSheet {...one} id={open.id} running={running} onImport={(like) => setAsked({ like })} onNavigate={onNavigate} />}
      {asked && <ImportForm configured={list.query.data?.configured} like={asked.like} onStarted={open.onOpen} onClose={() => setAsked(null)} />}
    </CatalogTabs>
  );
}
