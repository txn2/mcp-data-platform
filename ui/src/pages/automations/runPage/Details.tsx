import type { ReactNode } from "react";

import type { RunDetail } from "@/api/automations/run";
import type { Param } from "@/api/automations/one";
import { DocumentCard, TextBox } from "@/components/ui/document-parts";
import { CopyId, ItemLink, When } from "@/components/ui/values";
import { pathOfRef } from "@/lib/entityRefs";
import { formatBytes } from "@/lib/format";
import { plural, sayCount, sayDuration } from "@/lib/values";
import { toProject } from "@/pages/projects/words";
import type { One } from "../page/useOne";
import { Few } from "../parts/Few";
import { usePeople } from "../parts/useYou";
import { linkTo, toRun, toVersion } from "../routes";
import { nameOf as labelOf, sayValue } from "../run/values";
import { inText, STARTED_BY } from "../words";

const Fact = ({ label, children }: { label: ReactNode; children: ReactNode }) => (
  <div className="grid grid-cols-[7.5rem_minmax(0,1fr)] gap-3 py-1">
    <dt className="text-muted-foreground wrap-anywhere">{label}</dt>
    <dd className="min-w-0 wrap-anywhere">{children}</dd>
  </div>
);

function StartedBy({ run, one: { go, base } }: { run: RunDetail; one: One }) {
  const nameOf = usePeople([run.requested_by]);
  if (run.continues_run_id) {
    const to = toRun(run.script_id, run.continues_run_id, base);
    return <>The approval of <ItemLink name="an earlier run" href={linkTo(to)} onOpen={() => go(to)} /></>;
  }
  if (run.data) {
    const to = pathOfRef(run.data.reference);
    return <>Version {sayCount(run.data.version)} of {to ? <ItemLink name={run.data.name} href={linkTo(to)} onOpen={() => go(to)} /> : run.data.name}</>;
  }
  if (run.project_event) {
    const { changes, project } = run.project_event;
    const what = changes > 1 ? `${sayCount(changes)} changes` : STARTED_BY.project;
    return project ? <>{what} in <ItemLink name={project.name} href={linkTo(toProject(project.id))} onOpen={() => go(toProject(project.id))} /></> : <>{what} in several projects</>;
  }
  return <>{STARTED_BY[run.trigger] ?? "Something else"}{run.requested_by && `, ${inText(nameOf(run.requested_by))}`}</>;
}

function sayWork({ metrics: m, outputs }: RunDetail): string {
  const did = [m?.queries ? plural(m.queries, "query", "queries") : "", plural(outputs?.length ?? m?.exports ?? 0, "file")].filter(Boolean);
  return did.join(", ");
}

const sayTook = (run: RunDetail) => (run.duration_ms ? sayDuration(run.duration_ms) : undefined);

function Cost({ run }: { run: RunDetail }) {
  const { slowest_statement: slow, peak_memory_bytes: peak } = run.metrics ?? {};
  if (!run.started_at) return null;
  return (
    <>
      <Fact label="Work">{sayWork(run)}</Fact>
      {slow && <Fact label="Slowest query">{sayDuration(slow.elapsed_ms)}{slow.limit_ms ? `, of at most ${sayDuration(slow.limit_ms)}` : ""}</Fact>}
      {peak ? <Fact label="Memory used">At most {formatBytes(peak)}</Fact> : null}
    </>
  );
}

const lateBy = (run: RunDetail) => run.fire_time && Math.abs(new Date(run.fire_time).getTime() - new Date(run.started_at ?? run.created_at).getTime()) > 60_000;

/** Who or what started it, with which version, and what it took. */
export function Details({ run, one }: { run: RunDetail; one: One }) {
  const version = toVersion(run.script_id, run.version, one.base);
  const took = sayTook(run);
  return (
    <DocumentCard title="Details">
      <dl>
        <Fact label="Started by"><StartedBy run={run} one={one} /></Fact>
        <Fact label="Version"><ItemLink name={`${sayCount(run.version)}${run.version === one.row.version ? ", the current version" : ""}`} href={linkTo(version)} onOpen={() => one.go(version)} /></Fact>
        {run.environment && <Fact label="Environment">{run.environment}</Fact>}
        {took && <Fact label="Took">{took}</Fact>}
        {lateBy(run) && <Fact label="Planned for"><When at={run.fire_time!} /></Fact>}
        <Cost run={run} />
        {run.status === "running" && run.heartbeat_at && <Fact label="Answered last"><When at={run.heartbeat_at} /></Fact>}
        {one.admin && run.status === "running" && run.locked_by && <Fact label="Works on">{run.locked_by}</Fact>}
        <Fact label="For support"><CopyId id={run.id} what="the run’s number" /></Fact>
      </dl>
    </DocumentCard>
  );
}

/** What it was given, by the names a person knows. Those it does not ask for any more keep the name in code. */
export function GivenValues({ run, params }: { run: RunDetail; params: Param[] }) {
  const known = new Map(params.map((p) => [p.name, p]));
  const given = Object.entries(run.params ?? {});
  return (
    <DocumentCard title="Values it was given">
      {given.length === 0 ? <p className="text-muted-foreground">None.</p> : (
        <Few items={given} most={6}>
          {(shown) => (
            <dl>
              {shown.map(([name, value]) => {
                const p = known.get(name);
                return <Fact key={name} label={p ? labelOf(p) : name}><span className="line-clamp-3">{value === undefined || value === null || value === "" ? "Not filled in" : sayValue(value, p?.type ?? "string")}</span></Fact>;
              })}
            </dl>
          )}
        </Few>
      )}
    </DocumentCard>
  );
}

const written = (value: object) => JSON.stringify(value, null, 2);

function afterwards(run: RunDetail): string | undefined {
  if (run.status === "running") return "It has saved nothing so far.";
  if (run.cause === "state_conflict") return "It was not saved. The next run starts from what the other run saved.";
  if (run.status === "approved") return "The run after the approval saved it.";
  return "It saved nothing, so the next run starts from the same point.";
}

const Saved = ({ title, value }: { title: string; value: object }) => (
  <div className="grid gap-1"><h4 className="font-medium">{title}</h4><TextBox label={title}><code className="font-mono text-code">{written(value)}</code></TextBox></div>
);

/** What it remembered from the run before, and what it left for the next one. */
export function Memory({ run }: { run: RunDetail }) {
  const read = run.state_read ?? {};
  if (Object.keys(read).length === 0 && !run.state_revision && !run.state_written) return null;
  const failed = run.status === "failed" || run.state_checkpoint;
  return (
    <DocumentCard title="Memory between runs">
      <Saved title="At the start" value={read} />
      {run.state_written ? <Saved title={failed ? "Saved during the run" : "Saved at the end"} value={run.state_written} /> : <p className="text-muted-foreground">{afterwards(run)}</p>}
      {run.state_written && failed && <p className="text-muted-foreground">The next run continues from there.</p>}
    </DocumentCard>
  );
}
