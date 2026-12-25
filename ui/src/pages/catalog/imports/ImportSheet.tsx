import { Download } from "lucide-react";

import { skippedPath, useStopImport, type DataHubImport, type ImportReport, type useImport } from "@/api/admin/hooks/catalogImports";
import { useName } from "@/api/portal/hooks/names";
import { Button } from "@/components/ui/button";
import { JobPanel } from "@/components/ui/job";
import { ListSheet } from "@/components/ui/list-sheet";
import { Status } from "@/components/ui/status";
import { Fact, Facts, When } from "@/components/ui/values";
import { sayDuration } from "@/lib/values";
import { Long } from "@/pages/knowledge/parts/Long";
import type { Navigate } from "../CatalogTabs";
import { useSaving } from "../useSaving";
import { NotImported } from "./NotImported";
import { bare, broughtBy, byPortal, PORTAL, progressOf, sayFailure, skippedName, STATUS, STEPS } from "./words";

/** What the portal does by itself with an import that did not come to its end. */
const againByItself = (of: DataHubImport, otherwise = "") => (of.starts_again ? " The portal starts it again by itself after the next scan." : otherwise);

/** One import beside the list: how far it is, or what came of it. */
export function ImportSheet({ item, id, running, onImport, onNavigate, ...sheet }: ReturnType<typeof useImport> & {
  id: string;
  /** Another import is running, and only one can. */
  running: boolean;
  onImport: (like: DataHubImport) => void;
  onNavigate: Navigate;
}) {
  return (
    <ListSheet {...sheet} id={id} icon={Download} title={item ? `Import from ${bare(item.source_url)}` : "Import"} what="This import">
      {item && (
        <>
          <Began of={item} />
          {item.status === "running" ? <Going of={item} /> : <Ended of={item} />}
          {item.status !== "running" && <Ways of={item} running={running} onImport={onImport} />}
          {item.report && <Report of={{ ...item, report: item.report }} onNavigate={onNavigate} />}
        </>
      )}
    </ListSheet>
  );
}

function Began({ of: { started_at: at, started_by: by } }: { of: DataHubImport }) {
  const name = useName(byPortal(by) ? "" : by);
  return <p className="text-muted-foreground"><When at={at} /> by <bdi>{byPortal(by) ? PORTAL.toLowerCase() : (name ?? by)}</bdi></p>;
}

function Going({ of }: { of: DataHubImport }) {
  const stop = useStopImport();
  const { at, done, total } = progressOf(of);
  return (
    <JobPanel
      state="running"
      name="The import is running"
      steps={STEPS.map((name, i) => (i === 1 ? { name, total, unit: "table" } : { name }))}
      at={at}
      done={done}
      startedAt={of.started_at}
      leave="You can close this page. The import goes on."
      stop={{
        title: "Stop the import?",
        text: `What was imported until now stays in the catalog.${againByItself(of, " You can import again later, and only the rest is written.")}`,
        act: "Stop the import",
        run: async () => { await stop.mutateAsync(of.id); },
      }}
    />
  );
}

function sayEnd({ status, started_at: from, finished_at: to }: DataHubImport): string {
  if (status === "finished") return to ? `Finished in ${sayDuration(new Date(to).getTime() - new Date(from).getTime())}` : "Finished";
  return status === "failed" ? "The import failed" : status === "stopped" ? "The import was stopped" : "The import was interrupted";
}

/** Why there is no report, and what is in the catalog all the same. */
function sayLeft(of: DataHubImport): string {
  if (of.status === "failed") return `${sayFailure(of)} What was imported before the problem stays in the catalog.${againByItself(of)}`;
  const kept = `What was imported until then stays in the catalog.${againByItself(of, " Start it again to finish it.")}`;
  return of.status === "stopped" ? kept : `The portal was restarted before the import ended, so there is no report. ${kept}`;
}

function StoppedBy({ email }: { email: string }) {
  return <p className="text-muted-foreground">Stopped by <bdi>{useName(email) ?? email}</bdi></p>;
}

function Ended({ of }: { of: DataHubImport }) {
  const { status, error, stopped_by: by } = of;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-2">
      <p role="status" className="font-semibold"><Status word={sayEnd(of)} tone={STATUS[status].tone} /></p>
      {status !== "finished" && <p>{sayLeft(of)}</p>}
      {status === "stopped" && by && <StoppedBy email={by} />}
      {status === "failed" && error && (
        <section className="mt-2 grid grid-cols-[minmax(0,1fr)] gap-2">
          <h3 className="font-semibold">Technical details</h3>
          <Long><pre className="rounded-md bg-muted px-3 py-2.5 font-mono text-code whitespace-pre-wrap wrap-anywhere">{error}</pre></Long>
        </section>
      )}
    </div>
  );
}

function Ways({ of, running, onImport }: { of: DataHubImport; running: boolean; onImport: (like: DataHubImport) => void }) {
  const file = useSaving();
  return (
    <div className="flex flex-wrap items-center gap-2">
      <Button type="button" reason={running && "Another import is running."} onClick={() => onImport(of)}><Download aria-hidden />Import again…</Button>
      {of.not_imported > 0 && <Button type="button" variant="outline" busy={file.saving && "Downloading…"} onClick={() => file.save(skippedPath(of.id), skippedName(of))}><Download aria-hidden />Download what was not imported</Button>}
    </div>
  );
}

function Report({ of, onNavigate }: { of: DataHubImport & { report: ImportReport }; onNavigate: Navigate }) {
  return (
    <>
      <section className="grid grid-cols-[minmax(0,1fr)] gap-2">
        <h3 className="font-semibold">What was imported</h3>
        <Facts>{broughtBy(of.report).map(([label, value]) => <Fact key={label} label={label}>{value}</Fact>)}</Facts>
      </section>
      {of.not_imported > 0
        ? <NotImported of={of} onNavigate={onNavigate} />
        : <section className="grid gap-2"><h3 className="font-semibold">What was not imported</h3><p className="text-muted-foreground">Nothing was left out.</p></section>}
    </>
  );
}
