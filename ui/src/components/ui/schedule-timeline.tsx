import * as React from "react";
import { CalendarClock, ChevronLeft, ChevronRight, Clock, Search, TriangleAlert, X } from "lucide-react";

import { useIsMobile } from "@/hooks/useIsMobile";
import { useFocusAfter } from "@/lib/boardFocus";
import { clockChanges, dayNumber } from "@/lib/scheduleCron";
import { useHere } from "@/lib/scheduleHere";
import { busiest, chosenLanes, lanesOf, placeIn, spanOf, spanText, today, type Lane, type TimelineFilter, type TimelineRange, type TimelineSpan } from "@/lib/scheduleTimeline";
import { clockOf, dayText, listed, timeOf, type Here } from "@/lib/scheduleWords";
import { cn } from "@/lib/utils";
import { Button, IconButton } from "./button";
import { boxClass } from "./field";
import { entriesOf, ScheduleList } from "./schedule-list";
import { ScheduleDrawing, ScheduleKey, wordsOf, type LanesProps, type TimelineSchedule } from "./schedule-drawing";
import { Loading, NotLoaded, Note, Say } from "./say";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "./select";

export type { TimelineSchedule } from "./schedule-drawing";

const FILTERS: { value: TimelineFilter; label: string }[] = [
  { value: "", label: "All" },
  { value: "failed", label: "Something failed" },
  { value: "off", label: "Paused" },
  { value: "running", label: "Running or overdue" },
];
/** A select cannot hold an empty value. */
const ALL = "all";
const PAGE = 25;

/** Two views side by side, of which one is on. */
function Views<V extends string>({ label, value, options, onChange }: { label: string; value: V; options: [V, string][]; onChange: (v: V) => void }) {
  return (
    <div role="group" aria-label={label} className="flex overflow-hidden rounded-md border border-input">
      {options.map(([v, text]) => (
        <button key={v} type="button" aria-pressed={v === value} className="h-control min-w-11 cursor-pointer border-l border-l-border bg-card px-3 outline-none first:border-l-0 hover:bg-accent focus-visible:outline-2 focus-visible:outline-solid focus-visible:-outline-offset-2 focus-visible:outline-ring aria-pressed:bg-selected aria-pressed:font-medium aria-pressed:text-link" onClick={() => onChange(v)}>
          {text}
        </button>
      ))}
    </div>
  );
}

interface BarProps {
  range: TimelineRange;
  onRange: (range: TimelineRange) => void;
  title: string;
  here: Here;
  as: "drawing" | "list";
  onAs: (as: "drawing" | "list") => void;
}

function Bar({ range, onRange, title, here, as, onAs }: BarProps) {
  const week = range.by === "week";
  const step = (n: number) => onRange({ ...range, day: range.day + n * (week ? 7 : 1) });
  const isNow = spanOf(range, here.zone).first === spanOf({ ...range, day: today(here) }, here.zone).first;
  return (
    <div className="flex flex-wrap items-center gap-2">
      <IconButton label={week ? "The week before" : "The day before"} onClick={() => step(-1)}><ChevronLeft aria-hidden /></IconButton>
      <Button variant="outline" aria-disabled={isNow || undefined} onClick={() => !isNow && onRange({ ...range, day: today(here) })}>Today</Button>
      <IconButton label={week ? "The next week" : "The next day"} onClick={() => step(1)}><ChevronRight aria-hidden /></IconButton>
      <h3 className="min-w-0 px-1 text-base font-semibold max-md:-order-1 max-md:w-full"><span role="status">{title}</span></h3>
      <Views label="How much to show" value={range.by} options={[["day", "Day"], ["week", "Week"]]} onChange={(by) => onRange({ ...range, by })} />
      <Views label="Show as" value={as} options={[["drawing", "Drawing"], ["list", "List"]]} onChange={onAs} />
    </div>
  );
}

function Finder({ find, onFind, only, onOnly }: { find: string; onFind: (text: string) => void; only: TimelineFilter; onOnly: (only: TimelineFilter) => void }) {
  return (
    <>
      <div className="relative min-w-50 flex-1 md:max-w-80">
        <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden />
        <input
          type="search"
          data-focus="find"
          className={cn(boxClass, "pl-8.5")}
          placeholder="Find an automation"
          aria-label="Find an automation"
          value={find}
          onChange={(e) => onFind(e.target.value)}
          onKeyDown={(e) => e.key === "Escape" && find && onFind("")}
        />
      </div>
      <Select value={only || ALL} onValueChange={(v) => onOnly(v === ALL ? "" : (v as TimelineFilter))}>
        <SelectTrigger aria-label="Show" className="w-fit"><SelectValue /></SelectTrigger>
        <SelectContent>{FILTERS.map((f) => <SelectItem key={f.label} value={f.value || ALL}>{f.label}</SelectItem>)}</SelectContent>
      </Select>
    </>
  );
}

const lower = (text: string) => text.replace(/^(On|Every|Weekdays)/, (w) => w.toLowerCase());

/** The ones without a run here, so that nobody looks for them in vain. */
function NotHere({ lanes, all, week }: { lanes: Lane<TimelineSchedule>[]; all: TimelineSchedule[]; week: boolean }) {
  if (!lanes.length) return null;
  const names = lanes.slice(0, 4).map(({ schedule: s }) => {
    const twin = all.filter((x) => x.name === s.name).length > 1;
    const name = s.name.length > 48 ? `${s.name.slice(0, 46)}…` : s.name;
    return twin ? `${name} (${lower(wordsOf(s.cron))})` : name;
  });
  const more = lanes.length > 4 ? ` and ${lanes.length - 4} more` : "";
  return (
    <p className="text-xs break-words text-muted-foreground">
      {lanes.length} {lanes.length === 1 ? "schedule does" : "schedules do"} not run {week ? "this week" : "on this day"}: {more ? names.join(", ") : listed(names)}{more}.
    </p>
  );
}

function ClockNotes({ span, zone, here }: { span: TimelineSpan; zone: string; here: Here }) {
  return clockChanges(zone, span.first, span.days).map((c) => (
    <Note key={c.day}><span className="flex gap-2"><Clock className="mt-0.5 size-4 shrink-0" aria-hidden />The clocks go {c.forward ? "forward" : "back"} on {dayText(c.day, here)}, at {timeOf(c.wall, "UTC")}.</span></Note>
  ));
}

export interface ScheduleTimelineProps {
  schedules: TimelineSchedule[];
  /** The day or week on screen. The page brings the runs of what `spanOf` says it covers. */
  range: TimelineRange;
  onRange: (range: TimelineRange) => void;
  onOpen: (id: string) => void;
  /** What else can be done with one schedule, such as pausing it. */
  actions?: (schedule: TimelineSchedule) => React.ReactNode;
  /** Schedules the server could not read. `why` completes "cannot be read: …". */
  unreadable?: { id: string; name: string; why: string }[];
  state?: "loading" | "failed";
  onRetry?: () => void;
  /** Where a first schedule is made. */
  onStart?: () => void;
  here?: Here;
}

/** What many schedules start on one day or in one week: what ran, what comes
 * next and what starts at the same minute, as a drawing or as a list. */
export function ScheduleTimeline(props: ScheduleTimelineProps) {
  const here = useHere(props.here);
  if (props.state === "loading") return <Loading label="Loading the schedules" className="rounded-lg border bg-card px-3.5" />;
  if (props.state === "failed") {
    return <NotLoaded small what="The schedules" still="They still run. The schedules are not affected. Only this page failed to load them." onRetry={props.onRetry} className="rounded-lg border bg-card px-3.5" />;
  }
  if (!props.schedules.length && !props.unreadable?.length) {
    return (
      <Say icon={CalendarClock} title="Nothing runs by itself yet" className="max-w-none rounded-lg border bg-card px-3.5" actions={props.onStart && <Button onClick={props.onStart}>Go to Automations</Button>}>
        You set a schedule on the page of an automation. It then shows here, with what ran and what comes next.
      </Say>
    );
  }
  return <Filled {...props} here={here} />;
}

/** What is looked for, and how much of it is on screen. */
interface Choice {
  as: "drawing" | "list";
  find: string;
  only: TimelineFilter;
  /** The one minute whose runs are shown alone. */
  at: number | null;
  limit: number;
}

function Crowd({ crowd, here, text, onShow }: { crowd: { at: number; count: number }; here: Here; text: string; onShow: () => void }) {
  return (
    <p className="flex items-start gap-1.5 text-warn">
      <TriangleAlert className="mt-0.5 size-3.5 shrink-0" aria-hidden />
      <span className="min-w-0">
        {crowd.count} {crowd.at <= here.now ? "started" : "start"} at the same minute, {text}.{" "}
        <Button variant="link" data-focus="crowd" className="px-1 md:h-auto" onClick={onShow}>Show them</Button>
      </span>
    </p>
  );
}

function Nothing({ choice, week, onAll }: { choice: Choice; week: boolean; onAll: () => void }) {
  const chose = choice.find || choice.only || choice.at !== null;
  return (
    <p className="text-muted-foreground">
      {chose
        ? <>Nothing here fits what you chose. <Button variant="link" className="px-1" onClick={onAll}>Show all</Button></>
        : `Nothing runs ${week ? "this week" : "on this day"}.`}
    </p>
  );
}

function Runs({ lanes, all, choice, onOpen, actions, onMore }: {
  lanes: LanesProps;
  all: Lane<TimelineSchedule>[];
  choice: Choice;
  onOpen: (id: string) => void;
  actions: ScheduleTimelineProps["actions"];
  onMore: (first: string) => void;
}) {
  const { limit, as } = choice;
  const some = lanes.lanes;
  // A run is one line in the list, so the same step shows twice as many.
  const lines = limit * 2;
  const drawn = as === "drawing";
  const left = drawn ? some.length - limit : entriesOf(some).length - lines;
  return (
    <>
      {drawn
        ? <ScheduleDrawing {...lanes} all={all} limit={limit} actions={(s) => <><Button variant="outline" onClick={() => onOpen(s.id)}>Open the automation</Button>{actions?.(s)}</>} />
        : <ScheduleList {...lanes} limit={lines} onOpen={onOpen} />}
      {left > 0 && (
        <Button variant="link" className="justify-self-start px-0" onClick={() => onMore(drawn ? `row-${some[limit]!.schedule.id}` : `run-${lines}`)}>
          Show more. {left.toLocaleString("en-US")} {left === 1 ? "is" : "are"} left
        </Button>
      )}
    </>
  );
}

/** The lanes of the range on screen, and those of them that were chosen. */
function useLanes(schedules: TimelineSchedule[], range: TimelineRange, here: Here, choice: Choice) {
  const span = React.useMemo(() => spanOf(range, here.zone), [range, here.zone]);
  const all = React.useMemo(() => lanesOf(schedules, span), [schedules, span]);
  const place = React.useMemo(() => placeIn(span, here.zone), [span, here.zone]);
  const crowd = React.useMemo(() => busiest(all), [all]);
  const chosen = chosenLanes(all, choice);
  const some = chosen.filter((l) => l.runs.length).sort((a, b) => a.runs[0]!.at - b.runs[0]!.at);
  return { all, crowd, chosen, lanes: { lanes: some, span, title: spanText(span, here), here, place } };
}

function Filled({ schedules, range, onRange, onOpen, actions, unreadable = [], here }: ScheduleTimelineProps & { here: Here }) {
  const phone = useIsMobile();
  const [choice, setChoice] = React.useState<Choice>({ as: phone ? "list" : "drawing", find: "", only: "", at: null, limit: PAGE });
  const box = React.useRef<HTMLDivElement>(null);
  const focus = useFocusAfter(box);
  const { all, crowd, chosen, lanes } = useLanes(schedules, range, here, choice);
  const { span, title } = lanes;
  const week = span.days > 1;
  const { at } = choice;

  const choose = (change: Partial<Choice>) => setChoice({ ...choice, limit: PAGE, ...change });
  const showAll = () => {
    choose({ find: "", only: "", at: null });
    focus("find");
  };
  const minute = (t: number) => `${week ? `${dayText(dayNumber(t, here.zone), here).split(",")[0]} ` : ""}${timeOf(t, here.zone)}`;
  return (
    <div ref={box} className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-3">
      <Bar range={range} onRange={(r) => { choose({ at: null }); onRange(r); }} title={title} here={here} as={choice.as} onAs={(as) => choose({ as })} />
      <div className="flex flex-wrap items-center gap-2">
        <Finder find={choice.find} onFind={(find) => choose({ find })} only={choice.only} onOnly={(only) => choose({ only })} />
        {at !== null && (
          <Button variant="outline" data-focus="only-at" aria-label={`Only ${minute(at)}. Show all again`} onClick={() => { choose({ at: null }); focus("crowd", "find"); }}>
            Only {minute(at)}<X aria-hidden />
          </Button>
        )}
      </div>
      <ClockNotes span={span} zone={here.zone} here={here} />
      {unreadable.map((u) => (
        <Note key={u.id} tone="warn">“{u.name}” cannot be read: {u.why} It does not run. <Button variant="link" className="px-1" onClick={() => onOpen(u.id)}>Open it</Button></Note>
      ))}
      <div role="group" aria-label={title} className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-2 rounded-lg border bg-card p-3.5">
        {crowd && at === null && <Crowd crowd={crowd} here={here} text={minute(crowd.at)} onShow={() => { choose({ at: crowd.at }); focus("only-at"); }} />}
        {lanes.lanes.length > 0
          ? <Runs lanes={lanes} all={all} choice={choice} onOpen={onOpen} actions={actions} onMore={(first) => { choose({ limit: choice.limit + PAGE * 2 }); focus(first); }} />
          : <Nothing choice={choice} week={week} onAll={showAll} />}
        {at === null && <NotHere lanes={chosen.filter((l) => !l.runs.length)} all={schedules} week={week} />}
        {choice.as === "drawing" && <ScheduleKey lanes={lanes.lanes} />}
        <p className="text-xs text-muted-foreground">Times are {clockOf(here.zone)}, your own.</p>
      </div>
    </div>
  );
}
