import { useState } from "react";

import { Button } from "@/components/ui/button";
import { ListField } from "@/components/ui/choice-field";
import { Form } from "@/components/ui/form";
import { ScheduleField } from "@/components/ui/schedule-field";
import { ScheduleLine, type ScheduleLineProps } from "@/components/ui/schedule-line";
import { ScheduleTimeline, type TimelineSchedule } from "@/components/ui/schedule-timeline";
import { DAY, isEvery, readCron, runsBetween } from "@/lib/scheduleCron";
import { spanOf, today, type RunState, type TimelineRange } from "@/lib/scheduleTimeline";
import { cityOf, type Here } from "@/lib/scheduleWords";
import { LONG_NAME, type GalleryEntry } from "../types";

const HOME = "America/Chicago";
/** Tuesday, December 22, 2026, 4:10 PM in Chicago. */
const HERE: Here = { now: Date.UTC(2026, 11, 22, 22, 10), zone: HOME };
const at = (hour: number, minute: number) => Date.UTC(2026, 11, 22, hour + 6, minute);
const ZONES = [HOME, "America/Los_Angeles", "America/New_York", "Europe/Berlin", "Asia/Tokyo", "UTC"];

/** A form with a schedule in it, as a page would hold it. */
function Choosing({ start, zone: startZone = HOME, name, lastDay = true, ends, off, tried }: { start: string; zone?: string; name: string; lastDay?: boolean; ends?: string; off?: boolean; tried?: boolean }) {
  const [cron, setCron] = useState(start);
  const [zone, setZone] = useState(startZone);
  const [saved, setSaved] = useState("");
  return (
    <Form aria-label={name} className="w-full" onSubmit={() => setSaved(cron)}>
      <ScheduleField
        value={cron}
        onChange={setCron}
        zone={zone}
        here={HERE}
        lastDay={lastDay}
        ends={ends}
        off={off}
        zoneField={<ListField label="Time zone" required className="max-w-md" help={zone === HOME ? "This is your own." : `Yours is ${cityOf(HOME)}.`} value={zone} onChange={setZone} options={ZONES.map((z) => ({ value: z, label: cityOf(z) }))} />}
      />
      <div className="flex flex-wrap items-center gap-2">
        <Button type="submit">Add the schedule</Button>
        <Button type="button" variant="ghost">Cancel</Button>
        {saved && <span role="status">Saved {saved}</span>}
        {tried && <span className="text-xs text-muted-foreground">Press the button to see what is wrong.</span>}
      </div>
    </Form>
  );
}

const LINES: ({ name: string } & Omit<ScheduleLineProps, "here">)[] = [
  { name: "Send the shift plan", cron: "0 8 * * 1-5", zone: "America/Los_Angeles" },
  { name: "Load receipts", cron: "0 16 * * *", zone: HOME, status: { kind: "running", since: at(16, 0) } },
  { name: "Clean up the archive", cron: "5 16 * * 2", zone: HOME, status: { kind: "late", due: at(16, 5) } },
  { name: "Old price import", cron: "30 6 * * *", zone: HOME, status: { kind: "paused", by: "Alex Rivera" } },
  { name: "Weekly numbers for the board", cron: "0 8 * * 1", zone: HOME, status: { kind: "stopped" } },
  { name: "A day no year has", cron: "0 9 30 2 *", zone: HOME },
  { name: "Leap day check", cron: "0 9 29 2 *", zone: HOME },
  { name: "Stock for the web shop", cron: "0 25 * * *", zone: HOME },
  { name: LONG_NAME, cron: "5,20,35,50 6-22 * 1,3,5,7,9,11 1-5", zone: "America/Argentina/Buenos_Aires" },
  { name: "Copy the opening hours", cron: "15 6,12,18 * * *", zone: "Europe/London" },
  { name: "Make a poster", cron: "", zone: HOME },
];

function Lines() {
  return (
    <ul className="w-full rounded-lg border bg-card px-3.5">
      {LINES.map(({ name, ...line }) => (
        <li key={name} className="grid grid-cols-[minmax(0,1fr)] gap-0.5 border-t py-3 first:border-t-0">
          <b className="break-words">{name}</b>
          <ScheduleLine {...line} here={HERE} lastDay />
        </li>
      ))}
    </ul>
  );
}

type Made = Omit<TimelineSchedule, "id" | "runs">;
const MADE: Made[] = [
  { name: "Nightly store report", cron: "0 2 * * *", zone: HOME },
  { name: "Stock alerts", cron: "*/15 * * * *", zone: HOME },
  { name: "Weekly numbers for the board", cron: "0 8 * * 1", zone: HOME },
  { name: "Send the shift plan", cron: "0 8 * * 1-5", zone: HOME },
  { name: "Load receipts", cron: "0 9,13,17 * * *", zone: "America/New_York", status: { kind: "running", since: at(16, 0) } },
  { name: "Returns check", cron: "0 8 * * *", zone: HOME },
  { name: "Old price import", cron: "30 6 * * *", zone: HOME, status: { kind: "paused", by: "Alex Rivera" } },
  { name: "Month end for finance", cron: "0 9 31 * *", zone: "America/New_York" },
  { name: "Copy the opening hours", cron: "0 8 * * 1-5", zone: "Europe/Berlin" },
  { name: "Clean up the archive", cron: "5 16 * * 2", zone: HOME, status: { kind: "late", due: at(16, 5) } },
  { name: "Load receipts", cron: "0 7 * * 0", zone: HOME },
];
const MANY: Made[] = [
  ...MADE,
  ...Array.from({ length: 200 }, (_, i): Made => ({
    name: i % 40 === 3 ? `${LONG_NAME} ${i}` : `Store ${String(i + 1).padStart(3, "0")} numbers`,
    cron: i % 5 ? `0 ${i % 4 ? 8 : i % 24} * * *` : `${i % 60} ${i % 24} * * 1-5`,
    zone: HOME,
  })),
];

const mix = (text: string) => [...text].reduce((n, c) => (n * 31 + c.charCodeAt(0)) % 997, 7);

/** What a server would say of a run, made up but always the same. */
function stateOf({ name, status }: Made, runAt: number): RunState {
  if (status?.kind === "paused") return "off";
  if (runAt > HERE.now) return "planned";
  if (status?.kind === "running" && runAt === status.since) return "running";
  return status?.kind === "late" && runAt === status.due ? "late" : pastState(mix(name + runAt / 60_000));
}

const pastState = (n: number): RunState => (n % 19 === 3 ? "failed" : n % 41 === 7 ? "missed" : "done");

function schedulesOf(made: Made[], range: TimelineRange): TimelineSchedule[] {
  const span = spanOf(range, HOME);
  return made.map((m, i) => {
    const cron = readCron(m.cron);
    const runs = "error" in cron || isEvery(cron) ? [] : runsBetween(cron, m.zone, span.from, span.to);
    return { ...m, id: `s${i}`, runs: runs.map((r) => ({ at: r.at, state: stateOf(m, r.at) })) };
  });
}

function Timeline({ made, by = "day", day = today(HERE), odd }: { made: Made[]; by?: "day" | "week"; day?: number; odd?: boolean }) {
  const [range, setRange] = useState<TimelineRange>({ by, day });
  const [opened, setOpened] = useState("");
  return (
    <div className="w-full">
      <ScheduleTimeline
        schedules={schedulesOf(made, range)}
        range={range}
        onRange={setRange}
        onOpen={setOpened}
        here={HERE}
        actions={(s) => s.status?.kind !== "late" && <Button variant="ghost">{s.status?.kind === "paused" ? "Resume" : "Pause"}</Button>}
        unreadable={odd ? [{ id: "odd", name: "Stock for the web shop", why: "its time zone, Europe/Atlantis, does not exist." }] : undefined}
      />
      {opened && <p role="status" className="pt-2">This would open {opened}.</p>}
    </div>
  );
}

const none = { schedules: [], range: { by: "day", day: today(HERE) }, onRange: () => {}, onOpen: () => {}, here: HERE } as const;

export const schedules: GalleryEntry = {
  id: "schedules",
  title: "Schedules",
  covers: ["schedule-field", "schedule-parts", "schedule-answer", "schedule-line", "schedule-timeline", "schedule-drawing", "schedule-list"],
  use: "The control wherever a person decides when something runs again and again. The sentence everywhere a schedule is only mentioned. The drawing and its list only where several schedules meet.",
  avoid: "For one moment, use a date and a time. Never show an expression alone. One schedule needs its next five runs, not a drawing.",
  specimens: [
    { name: "A new schedule", show: () => <Choosing name="New schedule" start="0 8 * * 1-5" /> },
    { name: "In another time zone", show: () => <Choosing name="Far away" start="0 8 * * 1-5" zone="Asia/Tokyo" /> },
    { name: "Every few hours, with a last day", show: () => <Choosing name="Until June" start="0 */6 * * *" ends="2027-06-30" /> },
    { name: "The 31st, where the last day can be chosen", show: () => <Choosing name="Month end" start="0 9 31 * *" /> },
    { name: "The 31st, where it cannot", show: () => <Choosing name="Month end as today" start="0 9 31 * *" lastDay={false} off /> },
    { name: "The night the clocks change", show: () => <Choosing name="Clocks" start="30 2 * * *" /> },
    { name: "A cron expression", show: () => <Choosing name="Expression" start="0 9 1-7 * MON" /> },
    { name: "A wrong expression", show: () => <Choosing name="Wrong expression" start="0 25 * * *" tried /> },
    { name: "One line, for lists and pages", show: () => <Lines /> },
    { name: "What runs when: a day", show: () => <Timeline made={MADE} odd /> },
    { name: "A week the clocks change", show: () => <Timeline made={MADE.slice(0, 4)} by="week" day={Date.UTC(2027, 2, 14) / DAY} /> },
    { name: "200 of them in a week", show: () => <Timeline made={MANY} by="week" /> },
    { name: "One schedule", show: () => <Timeline made={MADE.slice(0, 1)} /> },
    { name: "Nothing yet", show: () => <div className="w-full"><ScheduleTimeline {...none} schedules={[]} onStart={() => {}} /></div> },
    { name: "Loading", show: () => <div className="w-full"><ScheduleTimeline {...none} schedules={[]} state="loading" /></div> },
    { name: "Did not load", show: () => <div className="w-full"><ScheduleTimeline {...none} schedules={[]} state="failed" onRetry={() => {}} /></div> },
  ],
};
