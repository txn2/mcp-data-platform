import { Clock, History, LayoutGrid, Lightbulb } from "lucide-react";

import { useName } from "@/api/portal/hooks/names";
import { useSession, type SessionPage as Page } from "@/api/portal/hooks/sessions";
import { PageHeader } from "@/components/patterns/PageHeader";
import { Button } from "@/components/ui/button";
import { SideCard } from "@/components/ui/detail-parts";
import { Loading, LoadingRows, NotLoaded, Note, Say } from "@/components/ui/say";
import { CopyId, ItemLink, When } from "@/components/ui/values";
import { formatUser } from "@/lib/formatUser";
import { goBack } from "@/lib/goBack";
import { inBase } from "@/lib/inApp";
import { plural, sayCount, sayDuration, sayWhen } from "@/lib/values";
import { MadeList, type Made } from "../../activity/Made";
import { isGone } from "../gone";
import { INSIGHT, KINDS, sessionsRoute } from "../words";
import { StepsList } from "./StepsList";

type Navigate = (path: string, opts?: { replace?: boolean }) => void;

interface Props {
  all: boolean;
  id: string;
  currentPath: string;
  onNavigate: Navigate;
}

/** One conversation or run read back (#3312): what was done, in order, what it saved, and what failed. */
export function SessionPage({ all, id, currentPath, onNavigate }: Props) {
  const { data, error, isFetching, refetch } = useSession(all, id);
  const back = { label: "Sessions", onOpen: () => goBack(onNavigate, sessionsRoute(all)) };
  if (data) return <Session page={data} back={back} all={all} currentPath={currentPath} onNavigate={onNavigate} />;
  return (
    <>
      <PageHeader crumbs={[back]} title="Session" />
      {!error && <Loading label="Loading the session"><LoadingRows rows={7} /></Loading>}
      {error && (isGone(error)
        ? <Say icon={History} title="This session is not here" actions={<Button type="button" onClick={() => onNavigate(sessionsRoute(all))}>Go to Sessions</Button>}>The address may have a mistake in it, or the session is older than what is kept.</Say>
        : <NotLoaded what="The session" still="Nothing is lost." onRetry={isFetching ? undefined : () => void refetch()} />)}
    </>
  );
}

function Session({ page, back, all, currentPath, onNavigate }: { page: Page; back: { label: string; onOpen: () => void } } & Omit<Props, "id">) {
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-3">
      <PageHeader crumbs={[back]} title={page.title} subtitle={<HowItWent page={page} all={all} />} />
      {page.running && <Note><b>It is still running.</b> New steps appear here by themselves.</Note>}
      <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-3.5 lg:grid-cols-[minmax(0,1fr)_18rem]">
        <StepsList all={all} session={page} currentPath={currentPath} onNavigate={onNavigate} />
        <aside aria-label="What came of it" className="grid grid-cols-[minmax(0,1fr)] gap-3.5 lg:pt-11">
          {page.script && <Automation script={page.script} onNavigate={onNavigate} />}
          <Saved page={page} onNavigate={onNavigate} />
        </aside>
      </div>
    </div>
  );
}

const lasted = ({ started_at, last_active_at }: Page) => Date.parse(last_active_at) - Date.parse(started_at);

/** One line of facts: who, when, how long, how many steps, how many failed. */
function HowItWent({ page, all }: { page: Page; all: boolean }) {
  const { kind, running, calls, failed } = page;
  const ms = lasted(page);
  return (
    <span className="flex flex-wrap items-center gap-x-4 gap-y-0.5">
      {all && <Caller person={page.person} />}
      <span>{KINDS[kind].was}</span>
      {all && page.persona && <span>Persona: {page.persona}</span>}
      {running ? <span className="inline-flex items-center gap-1 font-medium text-foreground"><Clock aria-hidden className="size-3.5" />Running now</span> : <When at={page.started_at} />}
      {ms > 0 && <span>{running ? "so far" : "took"} {sayDuration(ms)}</span>}
      <span>{plural(calls, "step")}, {failed > 0 ? <b className="font-semibold text-destructive">{sayCount(failed)} failed</b> : "none failed"}</span>
      <CopyId id={page.id} what="the session number" />
    </span>
  );
}

function Caller({ person }: { person: string }) {
  const name = useName(person);
  return <span className="text-foreground">{name ?? (person ? formatUser(person) : "Not known who")}</span>;
}

function Automation({ script, onNavigate }: { script: NonNullable<Page["script"]>; onNavigate: Navigate }) {
  const path = `/automations/${encodeURIComponent(script.id)}`;
  return (
    <SideCard>
      <h2 className="font-semibold">Automation</h2>
      <div><ItemLink name={script.name} href={inBase(path)} onOpen={() => onNavigate(path)} /></div>
      {script.version > 0 && <div className="text-xs text-muted-foreground">Version {script.version} ran</div>}
    </SideCard>
  );
}

const madeBy = ({ saved_assets, saved_insights }: Page): Made[] => [
  ...saved_assets.map((a) => ({ id: a.id, icon: LayoutGrid, name: a.name, about: a.deleted_at ? `Asset · deleted ${sayWhen(new Date(a.deleted_at))}` : `Asset · Version ${a.version}`, path: a.deleted_at ? undefined : `/assets/${encodeURIComponent(a.id)}` })),
  ...saved_insights.map((i) => ({ id: i.id, icon: Lightbulb, name: i.text, about: `Insight · ${INSIGHT[i.status] ?? i.status}`, path: `/knowledge/insights/${encodeURIComponent(i.id)}` })),
];

function Saved({ page, onNavigate }: { page: Page; onNavigate: Navigate }) {
  const made = madeBy(page);
  return (
    <SideCard>
      <h2 className="font-semibold">What it saved {made.length > 0 && <span className="font-normal text-muted-foreground">{sayCount(made.length)}</span>}</h2>
      {made.length === 0 && <p className="text-muted-foreground">{page.running ? "Nothing so far." : "Nothing was saved."}</p>}
      <MadeList made={made} onNavigate={onNavigate} />
    </SideCard>
  );
}
