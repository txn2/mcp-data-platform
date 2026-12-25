import { useState } from "react";
import { Download, EyeOff, Plug, RefreshCw, Table2 } from "lucide-react";

import { scansFile, useScannedConnection, useScans, type ScannedConnection } from "@/api/admin/hooks/catalogScans";
import { Button } from "@/components/ui/button";
import { ListPage, type ListColumn, type ListRow } from "@/components/ui/list";
import { openHere } from "@/components/ui/list-name";
import { Gap, When } from "@/components/ui/values";
import { inBase } from "@/lib/inApp";
import { useListAddress } from "@/lib/useListAddress";
import { sayDuration, sayNumber, sayWhen } from "@/lib/values";
import { connectionPath, tablesPath } from "../address";
import { CatalogTabs, type CatalogPartProps } from "../CatalogTabs";
import { LeaveOutForm } from "../settings/LeaveOutForm";
import { fileOfToday, useSaving } from "../useSaving";
import { kindWord, sayFound } from "../words";
import { ResultMark } from "./ResultMark";
import { ScanNotes } from "./ScanNotes";
import { ScanSheet } from "./ScanSheet";
import { useScanning } from "./useScanning";
import { RESULTS, sayNumberFound, sayWhy } from "./words";

const quiet = (text: string, none: string) => (text === none ? <Gap kind="none">{none}</Gap> : text);

function columnsOf(never: boolean): ListColumn<ScannedConnection>[] {
  const removed = (r: ScannedConnection) => (r.removed ? sayNumber(r.removed) : "None");
  const took = (r: ScannedConnection) => (r.finished_at ? sayDuration(r.took_seconds * 1000) : "None");
  const found = (r: ScannedConnection) => sayNumberFound(r)!;
  return [
    { id: "result", label: "Last scan", text: (r) => `${RESULTS[r.result].word} ${sayWhy(r, never).slice(0, 60)}`, cell: (r) => <ResultMark of={r} never={never} />, width: 300, order: "trouble" },
    { id: "finished", label: "When", text: (r) => (r.finished_at ? sayWhen(new Date(r.finished_at)) : "Never"), cell: (r) => (r.finished_at ? <When at={r.finished_at} /> : <Gap kind="none">Never</Gap>), width: 116, order: "time" },
    { id: "found", label: "Found", text: found, cell: (r) => (/^\d/.test(found(r)) ? found(r) : <Gap kind="none">{found(r)}</Gap>), width: 84, order: "amount", number: true },
    { id: "removed", label: "No longer found", text: removed, cell: (r) => quiet(removed(r), "None"), width: 130, order: "amount", number: true },
    { id: "took", label: "Took", text: took, cell: (r) => quiet(took(r), "None"), width: 100, order: "amount" },
    { id: "kind", label: "Type", text: (r) => kindWord(r.connection_kind), width: 90, order: "text" },
  ];
}

/** What a phone shows under the name: how it went, and the numbers below that. */
function PhoneLine({ of: r, never }: { of: ScannedConnection; never: boolean }) {
  const read = r.result !== "new" && r.result !== "failed";
  return (
    <span className="grid gap-0.5">
      <ResultMark of={r} never={never} />
      <span>
        {read && `${sayFound(r.connection_kind, r.found)} · `}
        {r.finished_at && <><When at={r.finished_at} /> · </>}
        {r.removed > 0 && `${sayNumber(r.removed)} no longer found · `}
        {kindWord(r.connection_kind)}
      </span>
    </span>
  );
}

/** What the last scan of each connection found (#3454). */
export function ScansPage({ currentPath, onNavigate }: CatalogPartProps) {
  const [state, onState, open] = useListAddress(currentPath, onNavigate);
  const list = useScans(state);
  const one = useScannedConnection(state, open, list);
  const scanning = useScanning(list);
  const file = useSaving();
  const [leaving, setLeaving] = useState<ScannedConnection | null>(null);
  const answer = list.query.data;
  const never = answer !== undefined && !answer.state.started_at;
  const busy = scanning.running !== undefined;
  const connections = "/admin/connections";

  const rowOf = (r: ScannedConnection): ListRow => ({
    id: r.id,
    name: r.connection,
    href: open.href(r.id),
    onOpen: () => open.onOpen(r.id),
    line: [<PhoneLine key="line" of={r} never={never} />],
    actions: [
      [
        { id: "scan", label: "Scan this connection", icon: RefreshCw, reason: r.scanning && "It is being scanned", onSelect: () => scanning.start(r) },
        { id: "leave-out", label: r.left_out.length > 0 ? "Leave out more…" : "Leave something out…", icon: EyeOff, onSelect: () => setLeaving(r) },
      ],
      [
        { id: "catalog", label: "Show what it has in the catalog", icon: Table2, reason: r.found + r.kept === 0 ? "The catalog has nothing of it" : undefined, onSelect: () => onNavigate(tablesPath(r.connection_kind, r.connection)) },
        { id: "connection", label: "Open the connection", icon: Plug, onSelect: () => onNavigate(connectionPath(r.connection_kind, r.connection)) },
      ],
    ],
  });

  return (
    <CatalogTabs tab="scans" onNavigate={onNavigate}>
      <ListPage
        {...list}
        within="bar"
        title="Scans"
        holds="The connections"
        nouns={["connection", "connections"]}
        icon={Plug}
        state={state}
        onState={onState}
        startSort={{ key: "result", dir: "asc" }}
        nameLabel="Connection"
        ranked={false}
        columns={columnsOf(never)}
        rowOf={rowOf}
        open={open.id}
        wraps
        action={list.all !== 0 && <Button type="button" busy={busy || scanning.starting ? "Scanning…" : undefined} onClick={() => scanning.start(null)}><RefreshCw aria-hidden />Scan now</Button>}
        filters={[
          { id: "result", label: "Last scan", options: list.choices("result", (v) => RESULTS[v as ScannedConnection["result"]]?.word).map((o) => ({ ...o, help: RESULTS[o.value as ScannedConnection["result"]]?.help })) },
          { id: "kind", label: "Type", options: list.choices("kind", kindWord) },
          { id: "removed", label: "No longer found", kind: "only", options: list.choices("removed").filter((o) => o.value === "yes") },
        ]}
        searchLabel="Search connections"
        more={list.total ? [[{ id: "file", label: "Download this list", hint: "A CSV file with every row of it", icon: Download, onSelect: () => file.save(scansFile(state), fileOfToday("catalog-scans")) }]] : undefined}
        notes={answer && answer.all > 0 && <ScanNotes answer={answer} scanning={scanning} onNavigate={onNavigate} />}
        emptyTitle="No connection can be scanned"
        empty={
          <>
            <p>Connections to Trino, to APIs and to GraphQL services are scanned. Add one of these first.</p>
            <p className="mt-3"><Button asChild variant="outline"><a href={inBase(connections)} onClick={openHere(() => onNavigate(connections))}>Open Connections</a></Button></p>
          </>
        }
      />
      {open.id && <ScanSheet {...one} id={open.id} never={never} scanning={scanning} onLeaveOut={setLeaving} onNavigate={onNavigate} />}
      {leaving && <LeaveOutForm of={leaving} onClose={() => setLeaving(null)} />}
    </CatalogTabs>
  );
}
