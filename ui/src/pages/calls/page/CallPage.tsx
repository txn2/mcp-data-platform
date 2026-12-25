import { useState } from "react";
import { ChevronLeft, ChevronRight, Download, LayoutGrid, PhoneCall, Sparkles, Table2, Waypoints } from "lucide-react";

import type { CallArtifact } from "@/api/admin/types/calls";
import { useCall, type CallPage as Page } from "@/api/portal/hooks/calls";
import { useStep } from "@/api/portal/hooks/sessions";
import { ArgumentsNotKept } from "@/components/ArgumentsNotKept";
import { Crumbs, PageHeader } from "@/components/patterns/PageHeader";
import { Button } from "@/components/ui/button";
import { CodeBlock } from "@/components/ui/code";
import { DocumentCard } from "@/components/ui/document-parts";
import { Loading, LoadingRows, NotLoaded, Say } from "@/components/ui/say";
import { Status } from "@/components/ui/status";
import { catalogHref, parseRef } from "@/lib/entityRefs";
import { goBack } from "@/lib/goBack";
import { displayRef } from "@/lib/refScheme";
import { plural, sayDuration } from "@/lib/values";
import { MadeList, type Made } from "../../activity/Made";
import { isGone } from "../../sessions/gone";
import { callPath, callsRoute, nameOf, RESULTS, whatRan } from "../words";
import { About } from "./About";
import { Publishing } from "./Publishing";
import { requestText, type Sent } from "./requestText";
import { SentFile } from "./SentFile";

type Navigate = (path: string) => void;
interface Props {
  all: boolean;
  id: string;
  onNavigate: Navigate;
}

/** One query or request (#3314): what ran, whether it worked, what came of it, and whether everyone should find it. */
export function CallPage({ all, id, onNavigate }: Props) {
  const { data, error, isFetching, refetch } = useCall(all, id);
  const back = { label: "Calls", onOpen: () => goBack(onNavigate, callsRoute(all)) };
  // Going to the next one starts afresh: nothing typed or decided stays from the last.
  if (data) return <Call key={data.id} page={data} back={back} all={all} onNavigate={onNavigate} />;
  return (
    <>
      <PageHeader crumbs={[back]} title="Call" />
      {!error && <Loading label="Loading the call"><LoadingRows rows={6} /></Loading>}
      {error && (isGone(error)
        ? <Say icon={PhoneCall} title="This call is not here" actions={<Button type="button" onClick={() => onNavigate(callsRoute(all))}>Go to Calls</Button>}>The address may have a mistake in it. {keptFor(error)}</Say>
        : <NotLoaded what="The call" still="Nothing is lost." onRetry={isFetching ? undefined : () => void refetch()} />)}
    </>
  );
}

/** How long a call is kept, which the server says beside that this one is not there. */
const keptFor = (error: Error) => /^This call is not here\. (.+)/.exec(error.message)?.[1];

/** The next one that waits. A decision takes this one out of the queue, so it is kept from before. */
function useNext({ queue }: Page): string | undefined {
  const now = queue.next ?? queue.previous;
  const [next, setNext] = useState(now);
  if (now && now !== next) setNext(now);
  return next;
}

function Call({ page, back, all, onNavigate }: { page: Page; back: { label: string; onOpen: () => void } } & Omit<Props, "id">) {
  const next = useNext(page);
  const [decided, setDecided] = useState(false);
  const onward = all && (next ? <Button type="button" onClick={() => onNavigate(callPath(all, next))}>Next one waiting</Button> : <p>Nothing else waits for review.</p>);
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-3">
      <PageHeader
        breadcrumb={<><Crumbs crumbs={[back]} label="Where this call is" />{all && !decided && <Queue queue={page.queue} onNavigate={onNavigate} />}</>}
        title={shortTitle(page)}
        subtitle={<HowItWent page={page} />}
      />
      <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-3.5 lg:grid-cols-[minmax(0,1fr)_18rem]">
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3.5">
          {page.error_message && <CodeBlock title="Why it failed" text={page.error_message} />}
          <WhatRan all={all} page={page} />
          {page.files_sent && page.files_sent.length > 0 && <DocumentCard title="Files it sent"><ul>{page.files_sent.map((f, i) => <SentFile key={i} file={f} onNavigate={onNavigate} />)}</ul></DocumentCard>}
          <Results page={page} onNavigate={onNavigate} />
          <Reads page={page} onNavigate={onNavigate} />
        </div>
        <aside aria-label="Publishing and details" className="grid grid-cols-[minmax(0,1fr)] gap-3.5">
          <Publishing all={all} page={page} onward={onward} onDecided={() => setDecided(true)} />
          <About all={all} page={page} onNavigate={onNavigate} />
        </aside>
      </div>
    </div>
  );
}

const LONG = 160;
function shortTitle(page: Page) {
  const name = nameOf(page);
  return !page.purpose && name.length > LONG ? `${name.slice(0, LONG)}…` : name;
}

/** The way through what waits, without the list in between. */
function Queue({ queue, onNavigate }: { queue: Page["queue"]; onNavigate: Navigate }) {
  if (queue.position === 0 || queue.total < 2) return null;
  const go = (to?: string) => ({ disabled: !to, onClick: () => to && onNavigate(callPath(true, to)) });
  return (
    <nav aria-label="Calls that wait for review" className="mb-2 flex flex-wrap items-center gap-2 rounded-lg border bg-card px-3.5 py-1.5 max-md:py-2.5">
      <span className="flex-1 max-md:basis-full">{queue.position} of {queue.total} waiting for review</span>
      <Button type="button" variant="outline" className="max-md:flex-1" {...go(queue.previous)}><ChevronLeft aria-hidden />Previous</Button>
      <Button type="button" variant="outline" className="max-md:flex-1" {...go(queue.next)}>Next<ChevronRight aria-hidden /></Button>
    </nav>
  );
}

const MEANS = { ...Object.fromEntries(Object.entries(RESULTS).map(([k, v]) => [k, v.help])), satisfied: "" } as Record<Page["outcome"], string>;
const FROM = { asset: "A result was saved", export: "Its result was exported", capture: "The assistant noted that it answered a question" };

function HowItWent({ page }: { page: Page }) {
  const { outcome, satisfied_by: by, reuse_count: again } = page;
  return (
    <span className="grid gap-0.5">
      {!page.purpose && <span>No reason was given for it.</span>}
      <span className="flex flex-wrap items-center gap-x-4 gap-y-0.5">
        <Status word={RESULTS[outcome].word} tone={RESULTS[outcome].tone} className="font-semibold text-foreground" />
        <span>{MEANS[outcome] || (by && FROM[by]) || RESULTS[outcome].help}</span>
        <span>took {sayDuration(page.duration_ms)}</span>
        {outcome !== "failed" && <span>{again > 0 ? `used again in ${plural(again, "later session")}` : "not used again since"}</span>}
      </span>
    </span>
  );
}

function WhatRan({ all, page }: { all: boolean; page: Page }) {
  const isRequest = page.kind === "api";
  // What was sent with a request is in the record of the step, which can be gone before the call is.
  const { data: event } = useStep(all, isRequest && !page.arguments_not_kept ? page.event_id : null);
  return (
    <>
      {page.arguments_not_kept && <ArgumentsNotKept connection={page.connection} />}
      <CodeBlock title="What ran" text={isRequest ? requestText(page, event?.parameters as Sent | undefined) : whatRan(page)} />
    </>
  );
}

const MADE: Record<CallArtifact["kind"], (a: CallArtifact) => Omit<Made, "id" | "name">> = {
  asset: (a) => ({ icon: LayoutGrid, about: "Asset", path: `/assets/${encodeURIComponent(a.id)}` }),
  export: (a) => ({ icon: Download, about: "Export", path: `/assets/${encodeURIComponent(a.id)}` }),
  capture: (a) => ({ icon: Sparkles, about: "Noted by the assistant", path: `/knowledge/insights/${encodeURIComponent(a.id)}` }),
};

const Numbered = ({ n }: { n: number }) => (n > 1 ? <>{n}</> : null);

function Results({ page: { artifacts = [] }, onNavigate }: { page: Page; onNavigate: Navigate }) {
  const made = artifacts.map((a) => ({ id: `${a.kind}-${a.id}`, name: a.name || "Without a name", ...MADE[a.kind](a) }));
  return (
    <DocumentCard title="Results made from this call" sub={<Numbered n={made.length} />}>
      {made.length === 0 ? <p className="text-muted-foreground">No result saved yet.</p> : <MadeList made={made} few={6} onNavigate={onNavigate} />}
    </DocumentCard>
  );
}

/** Where a table is, from its reference: the connection, then everything before its name. */
const placeOf = (reference: string) => {
  const [, connection = "", path = ""] = /^\w+:dataset:\([^,]*,([^,]*),(.*)\)$/.exec(displayRef(reference)) ?? [];
  return [connection, ...path.replace(/"/g, "").split(".").slice(0, -1)].filter(Boolean).join(" · ");
};

/** The operation a request called, by what the API catalog says of it. */
function askedOf({ asked, connection = "" }: Page): Made[] {
  if (!asked) return [];
  const { operation_id: op, spec, method, path, summary } = asked;
  const at = new URLSearchParams({ connection, ...(spec && { spec }), op });
  return [{ id: op, icon: Waypoints, name: summary || op, about: [`${method} ${path}`, connection].filter(Boolean).join(" · "), path: `/apis?${at}` }];
}

function Reads({ page, onNavigate }: { page: Page; onNavigate: Navigate }) {
  const { reads = [], kind, blocked } = page;
  if (kind !== "sql") {
    const made = askedOf(page);
    return <DocumentCard title="What it asked">{made.length > 0 ? <MadeList made={made} onNavigate={onNavigate} /> : <p className="text-muted-foreground">No description of this request was found in the API catalog.</p>}</DocumentCard>;
  }
  const tables = reads.map((r) => ({ id: r, icon: Table2, name: parseRef(r)?.fallbackLabel ?? r, about: placeOf(r), path: catalogHref(r) ?? undefined }));
  return (
    <DocumentCard title="What it read" sub={<Numbered n={tables.length} />}>
      {tables.length === 0 ? <p className="text-muted-foreground">{blocked === "reads_nothing" ? "It reads no table." : "None of its tables is in the catalog."}</p> : <MadeList made={tables} few={6} onNavigate={onNavigate} />}
    </DocumentCard>
  );
}
