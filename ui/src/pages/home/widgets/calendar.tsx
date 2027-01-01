import * as React from "react";
import { ChevronLeft, ChevronRight, CircleDot, Layers, Users, Zap, type LucideIcon } from "lucide-react";

import { useCalendar, type CalendarAsked, type CalendarDays, type CalendarItem, type CalendarKind } from "@/api/portal/hooks/calendar";
import { useNames } from "@/api/portal/hooks/names";
import { Button, IconButton } from "@/components/ui/button";
import { Loading, LoadingRows, NotLoaded } from "@/components/ui/say";
import { toAutomation } from "@/pages/automations/routes";
import { today as dayToday } from "@/pages/projects/work/workWords";
import { toWork } from "@/pages/projects/words";
import { cn } from "@/lib/utils";
import { sayHour } from "@/lib/values";
import { Folded, Nothing, Row } from "../Part";
import { dayByKey, daysAhead, daysShown, inMonthOf, sayFullDay, sayHeading, sayShown, step, type Span, type Start } from "./calendarDays";
import type { Go, Settings, Widget } from "./contract";

const ICONS: Record<CalendarKind, LucideIcon> = { work: CircleDot, team: Users, epic: Layers, run: Zap };
/** What a day lists before "Show more", so that a full month stays readable. */
const ROWS = 10;
/** What was just read by the widget is not read again when it draws. */
const JUST_READ = 10_000;

const isLate = (x: CalendarItem, today: string) => x.kind === "work" && x.day < today;

function askedFor(settings: Settings, at: string): CalendarAsked {
  const list = settings.view === "list";
  const days = list ? daysAhead(at) : daysShown(at, settings.view as Span, settings.start as Start);
  return { from: days[0]!, to: days[days.length - 1]!, kinds: settings.kinds as string[], project: String(settings.project), late: list };
}

function lineOf(x: CalendarItem, names: Record<string, string>): string {
  if (x.kind === "run") return `Automation · ${sayHour(new Date(x.at!))}`;
  const person = x.kind === "team" && x.person ? (names[x.person.toLowerCase()] ?? x.person) : "";
  return [x.kind === "epic" ? "Epic" : x.reference, x.project?.name, person].filter(Boolean).join(" · ");
}

const pathOf = (x: CalendarItem) => (x.kind === "run" ? toAutomation(x.id) : toWork(x.project!.id, x.reference!));

/** What is on a day, each with its project. */
function DayRows({ items, today, onNavigate }: { items: CalendarItem[]; today: string; onNavigate: Go }) {
  const names = useNames(items.map((x) => (x.kind === "team" ? x.person : undefined)));
  return (
    <Folded
      items={items}
      first={ROWS}
      show={(x) => <Row key={`${x.kind}-${x.id}-${x.at ?? ""}`} icon={ICONS[x.kind]} name={x.name} line={lineOf(x, names)} end={isLate(x, today) ? <span className="text-destructive">Late</span> : undefined} to={pathOf(x)} onNavigate={onNavigate} />}
    />
  );
}

const Head = ({ bad, children }: { bad?: boolean; children: React.ReactNode }) => <h3 className={cn("mt-2.5 mb-0.5 text-sm font-semibold first:mt-0", bad && "text-destructive")}>{children}</h3>;

/** Late work first, then the days that hold something. */
function NextDays({ data, today, onNavigate }: { data: CalendarDays; today: string; onNavigate: Go }) {
  const late = data.items.filter((x) => isLate(x, today));
  const days = daysAhead(today).map((day) => ({ day, items: data.items.filter((x) => x.day === day) })).filter(({ items }) => items.length > 0);
  if (late.length + days.length === 0) return <Nothing>Nothing in the next 14 days.</Nothing>;
  return (
    <div>
      {late.length > 0 && <><Head bad>Late</Head><DayRows items={late} today={today} onNavigate={onNavigate} /></>}
      {days.map(({ day, items }) => <React.Fragment key={day}><Head>{sayFullDay(day, today)}</Head><DayRows items={items} today={today} onNavigate={onNavigate} /></React.Fragment>)}
    </div>
  );
}

interface CellProps {
  day: string;
  /** undefined while the day is not loaded. */
  items?: CalendarItem[];
  today: string;
  chosen: boolean;
  outside: boolean;
  span: Span;
  onChoose: () => void;
}

/** What a day names where the calendar is wide enough, before "3 more". */
const mostNames = (span: Span) => (span === "week" ? 5 : 2);

/** What a day says to a screen reader: the names that it shows, in their order. */
const sayHeld = (items: CalendarItem[] | undefined, most: number) => {
  if (!items) return "not loaded yet";
  if (items.length === 0) return "nothing";
  return [...items.slice(0, most).map((x) => x.name), ...(items.length > most ? [`${items.length - most} more`] : [])].join(", ");
};

/** Up to three dots, for a calendar that is too narrow for names. */
const Dots = ({ n, late }: { n: number; late: boolean }) => (
  <span className="flex h-1.25 gap-0.75 @min-[560px]:hidden">{Array.from({ length: Math.min(n, 3) }, (_, i) => <i key={i} className={cn("size-1.25 rounded-full", late ? "bg-destructive" : "bg-link")} />)}</span>
);

function Names({ items, most, today }: { items: CalendarItem[]; most: number; today: string }) {
  return (
    <span className="hidden min-w-0 grid-cols-[minmax(0,1fr)] gap-0.5 @min-[560px]:grid">
      {items.slice(0, most).map((x) => <React.Fragment key={`${x.kind}-${x.id}-${x.at ?? ""}`}><span className={cn("block truncate rounded-xs bg-muted px-1.25 text-xs leading-4.5", isLate(x, today) && "text-destructive")}>{x.name}</span>{" "}</React.Fragment>)}
      {items.length > most && <span className="pl-1.25 text-xs text-muted-foreground">{items.length - most} more</span>}
    </span>
  );
}

function Cell({ day, items, today, chosen, outside, span, onChoose }: CellProps) {
  const held = items ?? [];
  return (
    <Button
      type="button"
      variant="ghost"
      data-day={day}
      tabIndex={chosen ? 0 : -1}
      aria-pressed={chosen}
      aria-label={`${sayFullDay(day, today)}, ${sayHeld(items, mostNames(span))}`}
      onClick={onChoose}
      className={cn(
        "grid h-auto min-h-11 min-w-0 shrink grid-cols-[minmax(0,1fr)] content-start justify-items-center gap-0.75 border-0 px-0.5 py-1 font-normal max-md:min-w-0",
        "@min-[560px]:justify-items-stretch @min-[560px]:rounded-none @min-[560px]:border-r @min-[560px]:border-b @min-[560px]:border-border @min-[560px]:px-1 @min-[560px]:text-left",
        span === "week" ? "@min-[560px]:min-h-35" : "@min-[560px]:min-h-22",
        chosen && "bg-selected ring-1 ring-primary ring-inset hover:bg-selected",
      )}
    >
      <span className={cn("h-5.5 w-5.5 justify-self-center rounded-full text-center leading-5.5 @min-[560px]:justify-self-start", outside && "text-muted-foreground", day === today && "bg-primary font-semibold text-primary-foreground")}>{Number(day.slice(8))}</span>{" "}
      <Dots n={held.length} late={held.some((x) => isLate(x, today))} />
      <Names items={held} most={mostNames(span)} today={today} />
    </Button>
  );
}

/** What the chosen day holds. */
function Chosen({ day, items, today, failed, onRetry, onNavigate }: { day: string; items?: CalendarItem[]; today: string; failed: boolean; onRetry: () => void; onNavigate: Go }) {
  return (
    <>
      <Head>{sayFullDay(day, today)}</Head>
      <div className="min-h-9">
        {items && (items.length ? <DayRows key={day} items={items} today={today} onNavigate={onNavigate} /> : <Nothing>Nothing on this day.</Nothing>)}
        {!items && (failed ? <NotLoaded small what="These days" onRetry={onRetry} /> : <Loading label="Loading these days" onRestart={onRetry}><LoadingRows rows={1} /></Loading>)}
      </div>
    </>
  );
}

/** A month or a week with its days, and below it what the chosen day holds. */
function Days({ settings, today, onNavigate }: { settings: Settings; today: string; onNavigate: Go }) {
  const [span, start] = [settings.view as Span, settings.start as Start];
  const [chosen, setChosen] = React.useState<string>();
  const at = chosen ?? today;
  const days = daysShown(at, span, start);
  const { data, isError, refetch } = useCalendar(askedFor(settings, at), { staleTime: JUST_READ });
  // While another month loads, the days it shares with the one before have what is known of them.
  const on = (day: string) => (data && data.from <= day && day <= data.to ? data.items.filter((x) => x.day === day) : undefined);
  const grid = React.useRef<HTMLDivElement>(null);
  const byKey = React.useRef(false);
  React.useEffect(() => {
    if (byKey.current) grid.current?.querySelector<HTMLElement>(`[data-day="${at}"]`)?.focus();
    byKey.current = false;
  }, [at]);
  const go = (e: React.KeyboardEvent) => {
    const to = dayByKey(e.key, at);
    if (!to || e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return;
    e.preventDefault();
    byKey.current = true;
    setChosen(to);
  };
  return (
    <div className="@container">
      <div className="flex items-center gap-0.5">
        <span aria-live="polite" className="flex-1 font-semibold">{sayShown(at, days, span)}</span>
        {at !== today && <Button type="button" variant="link" className="mr-1.5 h-auto px-0 max-md:min-h-11" onClick={() => setChosen(undefined)}>Today</Button>}
        <IconButton label={`Previous ${span}`} onClick={() => setChosen(step(at, span, -1))}><ChevronLeft /></IconButton>
        <IconButton label={`Next ${span}`} onClick={() => setChosen(step(at, span, 1))}><ChevronRight /></IconButton>
      </div>
      <div ref={grid} role="group" aria-label={sayShown(at, days, span)} onKeyDown={go} className="mt-1 grid grid-cols-7 gap-0.5 @min-[560px]:gap-0 @min-[560px]:border-t @min-[560px]:border-l">
        {days.slice(0, 7).map((d) => <span key={d} aria-hidden className="pb-0.5 text-center text-xs text-muted-foreground @min-[560px]:border-r @min-[560px]:border-b @min-[560px]:p-0.75">{sayHeading(d)}</span>)}
        {days.map((d) => <Cell key={d} day={d} items={on(d)} today={today} chosen={d === at} outside={span === "month" && !inMonthOf(d, at)} span={span} onChoose={() => setChosen(d)} />)}
      </div>
      <Chosen day={at} items={on(at)} today={today} failed={isError} onRetry={() => void refetch()} onNavigate={onNavigate} />
    </div>
  );
}

function Show({ data, settings, onNavigate }: { data: CalendarDays; settings: Settings; onNavigate: Go }) {
  const today = dayToday();
  if (data.project_gone) return <Nothing>This project is no longer available.</Nothing>;
  if (settings.view === "list") return <NextDays data={data} today={today} onNavigate={onNavigate} />;
  return <Days key={String(settings.view)} settings={settings} today={today} onNavigate={onNavigate} />;
}

/** Due dates and planned runs, by month, week or as a list (#3657). It reads the days around today; a month gone to is read where it is drawn. */
export const calendar: Widget<CalendarDays> = {
  useRead: (settings, on) => useCalendar(askedFor(settings, dayToday()), { on }),
  count: ({ items }) => items.length,
  none: "Nothing in the next 14 days.",
  Show,
  offers: (setting, choice, _settings, data) => setting !== "kinds" || choice === undefined || !data || data.kinds.some((k) => k === choice),
  always: true,
};
