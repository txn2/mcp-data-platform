import type { UseQueryResult } from "@tanstack/react-query";

import type { FolderGrant, PersonaPage } from "@/api/admin/hooks/personaPages";
import type { EffectiveAccess } from "@/api/admin/types";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { Loading, NotLoaded } from "@/components/ui/say";
import { plural } from "@/lib/values";
import { InnerLink } from "@/pages/connections/InnerLink";
import { Few } from "@/pages/connections/parts";
import { summaryOf, type PortalDraft, type SummaryLine } from "./portalWords";
import { referencesOf } from "./words";

interface SummaryProps {
  p: PersonaPage;
  was: PortalDraft;
  now: PortalDraft;
  report: UseQueryResult<EffectiveAccess>;
  grants: FolderGrant[];
  onTab: (tab: string) => void;
}

/** Everything the persona allows, and what is different in what is not saved yet. */
export function PortalSummary({ p, was, now, report, grants, onTab }: SummaryProps) {
  if (!report.data) return <SectionCard title="What the persona allows">{report.isError ? <NotLoaded small what="The summary" still="You can still change and save." onRetry={() => void report.refetch()} /> : <Loading label="Working it out" />}</SectionCard>;
  const before = summaryOf(p, was, report.data, grants);
  const lines = summaryOf(p, now, report.data, grants);
  return (
    <SectionCard title="What the persona allows">
      <dl>
        {lines.map((l, i) => (
          <div key={l.label} className="grid gap-x-3 border-b py-1.5 last:border-b-0 sm:grid-cols-[7.5rem_minmax(0,1fr)]">
            <dt className="text-muted-foreground">{l.label}</dt>
            <dd className="wrap-anywhere"><Line was={before[i]!} now={l} />{l.tab && <> <Button type="button" variant="link" size="text" aria-label={`Open ${l.label}`} onClick={() => onTab(l.tab!)}>Open</Button></>}</dd>
          </div>
        ))}
      </dl>
      {p.for === "internal" && p.roles.length > 0 && <p className="mt-2 text-muted-foreground">{whoReads(now)}</p>}
      {report.data.calls_excluded_by_config && <p className="mt-2 text-muted-foreground">What it calls is recorded, but not added to Calls. The configuration file says so.</p>}
    </SectionCard>
  );
}

/** Its roles decide who reads the folder, also for people who get another persona first. */
const whoReads = ({ portal }: PortalDraft) =>
  portal.resources === "none" || portal.resources === "own"
    ? "People with one of its roles who get another persona first can still read the folder of this one, if that persona lets them."
    : "Everyone with one of its roles reads the folder and the prompts of the persona, also when another persona comes first for them.";

function Line({ was, now }: { was: SummaryLine; now: SummaryLine }) {
  const diff = "block font-semibold text-link";
  if (!Array.isArray(now.value) || !Array.isArray(was.value)) {
    if (now.value === was.value) return now.value;
    return <><b>{now.value}</b><span className={diff}>Before: {was.value}</span></>;
  }
  const [a, b] = [was.value, now.value];
  const more = b.filter((x) => !a.includes(x));
  const less = a.filter((x) => !b.includes(x));
  const said = [more.length > 0 && `New: ${more.join(", ")}`, less.length > 0 && `No longer: ${less.join(", ")}`].filter(Boolean).join(". ");
  return <>{b.join(", ") || "Nothing"}{said && <span className={diff}>{said}</span>}</>;
}

/* ---------- what is set somewhere else ---------- */

const ROW = "flex items-start justify-between gap-3 border-b py-1.5 last:border-b-0";

export function Elsewhere({ p, report, go }: { p: PersonaPage; report?: EffectiveAccess; go: (path: string) => void }) {
  const lines = referencesOf(p.references);
  const anyone = report?.unscoped.anyone_endpoints ?? 0;
  return (
    <SectionCard title="Set in other places">
      <div className="grid gap-2">
        {lines.length === 0 && <p>Nothing else names this persona.</p>}
        <Few items={lines} few={8} label="Set in other places" idOf={(l) => l.id}>
          {(l) => <li className={ROW}><span className="min-w-0 wrap-anywhere">{l.text}{l.names && <span className="block text-muted-foreground">{l.names}</span>}</span>{l.to && <InnerLink to={l.to} go={go} className="shrink-0"><span className="sr-only">{l.text}: </span>Open {l.place}</InnerLink>}</li>}
        </Few>
        {p.for !== "external" && <ForEvery secrets={p.references.secrets.unrestricted} endpoints={report?.unscoped.any_caller_endpoints ?? 0} go={go} />}
        <p className="text-muted-foreground">{p.for !== "external" && anyone > 0 && `${plural(anyone, "endpoint is", "endpoints are")} open to anyone. `}Limits for the number of calls, and questions before a call, are not part of a persona.</p>
      </div>
    </SectionCard>
  );
}

function ForEvery({ secrets, endpoints, go }: { secrets: number; endpoints: number; go: (path: string) => void }) {
  if (secrets + endpoints === 0) return null;
  return (
    <>
      <h3 className="font-semibold">For every persona</h3>
      <ul>
        {secrets > 0 && <li className={ROW}><span className="min-w-0">{plural(secrets, "secret")} that {secrets === 1 ? "is" : "are"} not limited to a persona</span><InnerLink to="/admin/secrets" go={go} className="shrink-0">Open Secrets</InnerLink></li>}
        {endpoints > 0 && <li className={ROW}><span className="min-w-0">{plural(endpoints, "endpoint")} that everyone who is signed in can call</span><InnerLink to="/admin/automations/endpoints" go={go} className="shrink-0">Open Endpoints</InnerLink></li>}
      </ul>
    </>
  );
}
