import { useState } from "react";
import { ChevronDown, ChevronRight, Copy } from "lucide-react";

import { useEndpointFailures, type EndpointNumbers, type FailedWith, type OneFailure } from "@/api/automations/endpoints";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Button } from "@/components/ui/button";
import { DocumentCard, TextBox } from "@/components/ui/document-parts";
import { Loading, LoadingRows, NotLoaded } from "@/components/ui/say";
import { copyText } from "@/lib/copyLink";
import { plural, sayDateAndHour, sayDuration, sayWhen } from "@/lib/values";
import { ADMIN, toVersion } from "../routes";
import type { Navigate } from "../words";

// The requests on which the automation broke: the same failure once, with how
// often, or one by one. What it says may come from the caller, so it is text.

const FIRST_LINE = 160;
const firstLine = (text: string) => text.split("\n")[0]!;

interface Shown {
  id: string;
  title: string;
  /** All that was said, where that is more than the title. */
  text: string;
  version?: number;
  aside: React.ReactNode;
  under?: string;
  times?: string[];
  count?: number;
}

interface RowProps {
  row: Shown;
  open: boolean;
  onOpen: () => void;
  onVersion: (v: number) => void;
}

function Times({ times, count }: { times: string[]; count: number }) {
  const [all, setAll] = useState(false);
  const shown = all ? times : times.slice(0, 6);
  return (
    <div>
      <b className="font-semibold">{count > times.length ? `The newest ${times.length} of ${plural(count, "time")}` : "When"}</b>
      <ul>{shown.map((t) => <li key={t}>{sayDateAndHour(new Date(t))}</li>)}</ul>
      {times.length > 6 && <Button type="button" variant="link" className="px-0" onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${times.length}`}</Button>}
    </div>
  );
}

function Row({ row, open, onOpen, onVersion }: RowProps) {
  const Arrow = open ? ChevronDown : ChevronRight;
  const long = row.text.length > FIRST_LINE || row.text.includes("\n");
  return (
    <li className="border-t">
      <Button type="button" variant="ghost" wrap aria-expanded={open} className="h-auto w-full justify-start gap-2 rounded-none px-1 py-2.5 text-left font-normal" onClick={onOpen}>
        <Arrow aria-hidden className="mt-0.5 self-start" />
        <span className="flex min-w-0 flex-1 flex-wrap items-baseline justify-between gap-x-4 gap-y-0.5">
          <span className="min-w-0 flex-[1_1_16rem]">
            <span className="line-clamp-2 wrap-anywhere">{row.title}</span>
            {row.under && <span className="block text-xs text-muted-foreground">{row.under}</span>}
          </span>
          <span className="text-muted-foreground">{row.aside}</span>
        </span>
      </Button>
      {open && (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-2.5 pr-1 pb-3 pl-7">
          {long && <TextBox label="The full message"><span className="font-mono text-code">{row.text}</span></TextBox>}
          <div className="flex flex-wrap gap-2">
            <Button type="button" variant="outline" onClick={() => copyText(row.text, "The message")}><Copy aria-hidden />Copy the message</Button>
            {row.version !== undefined && <Button type="button" variant="outline" onClick={() => onVersion(row.version!)}>Open version {row.version} of the code</Button>}
          </div>
          {row.times && row.times.length > 1 && <Times times={row.times} count={row.count ?? row.times.length} />}
        </div>
      )}
    </li>
  );
}

const lined = (f: FailedWith) => (f.line ? `Line ${f.line}: ${f.message}` : f.message);
const answer = (status: number | undefined) => (status === 504 ? "504, too slow" : `${status ?? 500}, failed`);

/** One message. What was corrected since says so: nobody has to look at it again. */
function byMessage({ saved_at, version }: EndpointNumbers) {
  return (f: FailedWith, i: number): Shown => ({
    id: `m${i}`,
    title: lined(f),
    text: f.text ?? lined(f),
    version: f.version,
    times: f.times,
    count: f.count,
    under: saved_at && version && f.last_at < saved_at ? `Not seen since version ${version} was saved, ${sayWhen(new Date(saved_at))}` : undefined,
    aside: <><b className="font-semibold text-foreground">{plural(f.count, "time")}</b> · {f.count > 1 && "last "}{sayWhen(new Date(f.last_at))}</>,
  });
}

const oneByOne = (f: OneFailure): Shown => ({
  id: f.id,
  title: firstLine(f.error),
  text: f.error,
  version: f.version,
  aside: [sayDateAndHour(new Date(f.created_at)), f.method, answer(f.status), f.duration_ms !== undefined && sayDuration(f.duration_ms), f.version !== undefined && `version ${f.version}`].filter(Boolean).join(" · "),
});

function Rows({ rows, first, onVersion }: { rows: Shown[]; first: number; onVersion: (v: number) => void }) {
  const [open, setOpen] = useState<string | null>(null);
  const [all, setAll] = useState(false);
  return (
    <>
      <ul>{(all ? rows : rows.slice(0, first)).map((r) => <Row key={r.id} row={r} open={open === r.id} onOpen={() => setOpen(open === r.id ? null : r.id)} onVersion={onVersion} />)}</ul>
      {rows.length > first && <div><Button type="button" variant="link" className="px-0" onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${rows.length}`}</Button></div>}
    </>
  );
}

function OneByOne({ name, onVersion }: { name: string; onVersion: (v: number) => void }) {
  const { data, isError, refetch } = useEndpointFailures(name, true);
  if (isError) return <NotLoaded small what="The failed requests" onRetry={() => void refetch()} />;
  if (!data) return <Loading label="Loading the failed requests"><LoadingRows rows={3} /></Loading>;
  return <Rows rows={(data.failures ?? []).map(oneByOne)} first={10} onVersion={onVersion} />;
}

type By = "message" | "each";

export function Failures({ of, titleRef, onNavigate }: { of: EndpointNumbers; titleRef: React.Ref<HTMLHeadingElement>; onNavigate: Navigate }) {
  const [by, setBy] = useState<By>("message");
  const { failures, endpoint } = of;
  const total = failures.reduce((n, f) => n + f.count, 0);
  const more = of.failure_kinds - failures.length;
  const onVersion = (v: number) => onNavigate(toVersion(endpoint.automation.id, v, ADMIN));
  if (total === 0) return <DocumentCard titleRef={titleRef} title="Failed requests" sub="Last 7 days"><p className="text-muted-foreground">No request failed in the last 7 days.</p></DocumentCard>;
  return (
    <DocumentCard
      titleRef={titleRef}
      title="Failed requests"
      sub={`${by === "each" && total > 50 ? `The newest 50 of ${total}` : plural(total, "request")} in the last 7 days. They are deleted after 7 days. The caller does not see the message.`}
      tools={total > 1 && <SegmentedControl label="Show failed requests" value={by} onChange={setBy} options={[{ value: "message", label: "By message", text: "By message" }, { value: "each", label: "One by one", text: "One by one" }]} />}
    >
      {by === "each" ? <OneByOne name={endpoint.name} onVersion={onVersion} /> : <Rows key="message" rows={failures.map(byMessage(of))} first={6} onVersion={onVersion} />}
      {by === "message" && more > 0 && <p className="text-xs text-muted-foreground">{plural(more, "other message")} {more === 1 ? "is" : "are"} not shown.</p>}
    </DocumentCard>
  );
}
