import type { ReactNode } from "react";
import { Copy, EyeOff, Plug, RefreshCw } from "lucide-react";

import type { ScannedConnection, useScannedConnection } from "@/api/admin/hooks/catalogScans";
import { Button } from "@/components/ui/button";
import { ListSheet } from "@/components/ui/list-sheet";
import { Note } from "@/components/ui/say";
import { Status } from "@/components/ui/status";
import { Fact, Facts, When } from "@/components/ui/values";
import { copyText } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { openHere } from "@/components/ui/list-name";
import { plural, sayCount, sayDuration } from "@/lib/values";
import { Few } from "@/pages/knowledge/parts/Few";
import { Long } from "@/pages/knowledge/parts/Long";
import { connectionPath } from "../address";
import type { Navigate } from "../CatalogTabs";
import { entryWord } from "../settings/entries";
import { kindWord, sayFound } from "../words";
import type { Scanning } from "./useScanning";
import { RESULTS } from "./words";

interface SheetProps {
  id: string;
  never: boolean;
  scanning: Scanning;
  onLeaveOut: (of: ScannedConnection) => void;
  onNavigate: Navigate;
}

/** One connection beside the list: what the last scan of it did, whole. */
export function ScanSheet({ item, id, ...props }: ReturnType<typeof useScannedConnection> & SheetProps) {
  const { never, scanning, onLeaveOut, onNavigate, ...sheet } = props;
  return (
    <ListSheet {...sheet} id={id} icon={Plug} title={item?.connection ?? "Connection"} what="This connection">
      {item && (
        <>
          <Standing of={item} never={never} />
          <Ways of={item} scanning={scanning} onNavigate={onNavigate} />
          {!item.scanning && <Answer of={item} />}
          <LeftOut of={item} onLeaveOut={onLeaveOut} />
        </>
      )}
    </ListSheet>
  );
}

const SAID = {
  complete: () => "The last scan read everything",
  partly: (n: number) => `The last scan could not read ${plural(n, "part")}`,
  nothing: () => "The last scan found nothing",
  failed: () => "The last scan failed",
  new: () => "Not scanned yet",
};

/** What it means, and what to do about it. */
function sayMeaning({ result, connection_kind: kind, kept }: ScannedConnection, never: boolean): string {
  if (result === "new") return `${never ? "No scan has run yet" : "It was added after the last scan"}, so its tables or operations are not in the catalog yet. The next scan reads it${never ? "" : " too"}.`;
  if (result === "failed") return `${kept ? `What earlier scans found stays in the catalog: ${sayFound(kind, kept)}. Nothing was marked as gone.` : "Nothing of it is in the catalog yet."} Correct the problem on the page of the connection, then scan it again.`;
  if (result !== "nothing") return "";
  return kind === "trino" ? "Look whether the user of this connection may see any tables." : "The portal has no description of the operations of this service. Give the connection an API catalog, or let it read the description of the service.";
}

function Standing({ of, never }: { of: ScannedConnection; never: boolean }) {
  const { scanning, result, unread, connection_kind: kind } = of;
  const meaning = scanning ? "" : sayMeaning(of, never);
  return (
    <div className="grid gap-1.5">
      <p className="text-muted-foreground">{kindWord(kind)}</p>
      <p role="status" className="font-semibold">
        {scanning ? <Status word={scanning === "waiting" ? "Waits to be scanned" : "Scanning…"} tone={scanning === "waiting" ? "wait" : "go"} /> : <Status word={SAID[result](unread.length)} tone={RESULTS[result].tone} />}
      </p>
      {meaning && <p>{meaning}</p>}
    </div>
  );
}

function Ways({ of, scanning, onNavigate }: { of: ScannedConnection; scanning: Scanning; onNavigate: Navigate }) {
  const path = connectionPath(of.connection_kind, of.connection);
  const busy = of.scanning || (scanning.starting && scanning.failed === null);
  return (
    <div className="grid gap-2">
      {scanning.failed && <Note tone="error"><b>The scan was not started.</b> {scanning.failed.why}</Note>}
      <div className="flex flex-wrap items-center gap-2">
        <Button type="button" busy={busy ? "Scanning…" : undefined} onClick={() => scanning.start(of)}><RefreshCw aria-hidden />Scan this connection</Button>
        <Button asChild variant="outline"><a href={inBase(path)} onClick={openHere(() => onNavigate(path))}>Open the connection</a></Button>
      </div>
    </div>
  );
}

function Part({ title, children }: { title: string; children: ReactNode }) {
  return <section className="grid grid-cols-[minmax(0,1fr)] gap-2"><h3 className="font-semibold">{title}</h3>{children}</section>;
}

/** What it answered, what could not be read and what was found. */
function Answer({ of }: { of: ScannedConnection }) {
  const { result, error = "", connection_kind: kind, found, removed, took_seconds: took, finished_at: finished, unread } = of;
  if (result === "new") return null;
  if (result === "failed") {
    return (
      <Part title={kind === "api" ? "What went wrong" : "What the connection answered"}>
        <Long><pre className="rounded-md bg-muted px-3 py-2.5 font-mono text-code whitespace-pre-wrap wrap-anywhere">{error}</pre></Long>
        <div><Button type="button" variant="outline" onClick={() => copyText(error, "The answer")}><Copy aria-hidden />Copy</Button></div>
      </Part>
    );
  }
  return (
    <>
      {unread.length > 0 && (
        <Part title="What could not be read">
          <Few items={unread} limit={5}>{(shown) => <ul className="grid border-t">{shown.map((u) => <li key={u.path} className="border-b py-2 wrap-anywhere"><b className="font-mono text-code">{u.path}</b><span className="block text-muted-foreground">{u.error}</span></li>)}</ul>}</Few>
          <p className="text-muted-foreground">Tables that earlier scans found there stay in the catalog.</p>
        </Part>
      )}
      <Part title="What was found">
        <Facts>
          <Fact label="Found">{sayFound(kind, found)}</Fact>
          <Fact label="No longer found">{removed ? `${sayFound(kind, removed)}. ${removed === 1 ? "It is" : "They are"} marked in the catalog, and what people wrote is kept.` : "None"}</Fact>
          <Fact label="Took">{sayDuration(took * 1000)}</Fact>
          {finished && <Fact label="Finished"><When at={finished} /></Fact>}
        </Facts>
      </Part>
    </>
  );
}

const SHOWN = 6;

function LeftOut({ of, onLeaveOut }: { of: ScannedConnection; onLeaveOut: (of: ScannedConnection) => void }) {
  const { left_out: parts, connection_kind: kind } = of;
  return (
    <Part title={parts.length > 0 ? `What is left out: ${sayCount(parts.length)}` : "What is left out"}>
      {parts.length > 0
        ? <Few items={parts} limit={SHOWN}>{(shown) => <ul className="grid border-t">{shown.map((entry) => <li key={entry} className="flex items-baseline justify-between gap-3 border-b py-2"><span className="min-w-0 font-mono text-code wrap-anywhere">{entry}</span><span className="shrink-0 text-muted-foreground">{entryWord(kind, entry)}</span></li>)}</ul>}</Few>
        : <p className="text-muted-foreground">Nothing. Everything that this connection shows is scanned.</p>}
      <div><Button type="button" variant="outline" onClick={() => onLeaveOut(of)}><EyeOff aria-hidden />{parts.length > 0 ? "Leave out more…" : "Leave something out…"}</Button></div>
    </Part>
  );
}
