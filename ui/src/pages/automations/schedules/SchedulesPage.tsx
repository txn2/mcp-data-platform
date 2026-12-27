import { useState } from "react";
import { CalendarClock, Pause, Play, Plus } from "lucide-react";

import { useSchedules, useTimeline, type TimelineMore } from "@/api/automations/schedules";
import type { Schedule } from "@/api/automations/types";
import { useListViews } from "@/api/portal/hooks/listViews";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Button } from "@/components/ui/button";
import { ListPage } from "@/components/ui/list";
import type { ListView } from "@/components/ui/list-views";
import { Note } from "@/components/ui/say";
import { useIsMobile } from "@/hooks/useIsMobile";
import { EMPTY_LIST, type ListState } from "@/lib/list";
import { useHere } from "@/lib/scheduleHere";
import type { Here } from "@/lib/scheduleWords";
import { useListAddress } from "@/lib/useListAddress";
import { sayCount } from "@/lib/values";
import { AutomationsFrame } from "../parts/AutomationsFrame";
import { useMayWrite } from "../parts/useMayWrite";
import { useSegment } from "../parts/useSegment";
import { useYou } from "../parts/useYou";
import { baseOf } from "../routes";
import type { Navigate } from "../words";
import { sayBusyAt } from "./BusyNote";
import type { Folds } from "./PartHead";
import { columnsOf, filtersOf, rowOf, type RowDoing } from "./rowOf";
import { ScheduleSheet } from "./ScheduleSheet";
import { dayId } from "./scheduleText";
import { spanAt, spanOf, type PartId } from "./spans";
import { TimeBar, Timeline, type Shown } from "./Timeline";
import { useShown } from "./useShown";
import { useTurn } from "./useTurn";

const READY: ListView[] = [{ id: "often", name: "Every few minutes", look: { ...EMPTY_LIST, filters: { how_often: ["minutes"] } } }];

type Segment = "yours" | "paused";

function emptyOf(now: Segment | "all", writes: boolean, onAll: () => void) {
  const title = { all: "No automation runs on a schedule yet", yours: "None of your automations has a schedule", paused: "No schedule is paused" }[now];
  return {
    emptyTitle: title,
    empty: (
      <>
        {now !== "paused" && writes && "Add a schedule, and the automation starts by itself at the times that you select."}
        {now !== "all" && <span className="mt-2 block"><Button type="button" variant="link" className="px-0" onClick={onAll}>Show all schedules</Button></span>}
      </>
    ),
  };
}

/** Rows chosen in the list, and pausing or resuming them together. */
function useSelection(rows: Schedule[], turn: (list: Schedule[], on: boolean) => void) {
  const [ids, setIds] = useState<Set<string>>(new Set());
  const chosen = () => rows.filter((s) => ids.has(s.id));
  return {
    ids,
    onChange: setIds,
    max: 500,
    actions: [[
      { id: "pause", label: "Pause", icon: Pause, onSelect: () => turn(chosen(), false) },
      { id: "resume", label: "Resume", icon: Play, onSelect: () => turn(chosen(), true) },
    ]],
  };
}

/** Both ways to see the schedules: over time, and as a list. Only the shown one is read. */
function useBoth(state: ListState, asList: boolean, shown: Shown, here: Here) {
  const list = useSchedules(state, asList);
  const drawn = useTimeline(state, { by: shown.by, from: dayId(spanAt(shown.by, shown.day, here.zone).first), zone: here.zone }, !asList);
  return { list, drawn, now: asList ? list : drawn };
}

/** The parts of the timeline that are folded, whatever is shown in them. */
function useFolds(): Folds {
  const [folded, setFolded] = useState<ReadonlySet<PartId>>(new Set());
  return {
    has: (part) => folded.has(part),
    turn: (part) => setFolded((was) => (was.has(part) ? new Set([...was].filter((p) => p !== part)) : new Set([...was, part]))),
  };
}

/** "Show only these 9": it holds for the time and the filters it was chosen with (#3645). */
function useBusy(answer: TimelineMore | undefined, asked: string, here: Here) {
  const [chosen, setChosen] = useState({ at: "", asked: "" });
  const busy = answer?.busy;
  const only = busy !== undefined && chosen.at === busy.at && chosen.asked === asked;
  return {
    only,
    at: busy ? sayBusyAt(busy, spanOf(answer!, here.zone).by, here) : "",
    schedules: busy?.schedules.length ?? 0,
    onOnly: (on: boolean) => setChosen(on && busy ? { at: busy.at, asked } : { at: "", asked: "" }),
  };
}

type Read = ReturnType<typeof useBoth>["now"];

function useSchedulesHere(currentPath: string, onNavigate: Navigate) {
  const here = useHere();
  const [state, onState] = useListAddress(currentPath, onNavigate);
  const segment = useSegment<Segment>(state, onState);
  const view = useShown(currentPath, onNavigate, here);
  const both = useBoth(state, view.asList, view.shown, here);
  const folds = useFolds();
  const busy = useBusy(both.drawn.query.data, currentPath, here);
  return { here, segment, view, both, folds, busy };
}

type Page = ReturnType<typeof useSchedulesHere>;

const countOf = (read: Read, value: string) => read.query.data?.filters.show?.find((s) => s.value === value)?.count ?? 0;

/** Whose schedules. */
function Whose({ page: { segment, both } }: { page: Page }) {
  const all = both.now.all ?? 0;
  if (all === 0) return null;
  return (
    <SegmentedControl
      label="Show"
      value={segment.now}
      onChange={segment.onShow}
      options={[
        { value: "yours", label: "Yours", text: `Yours ${sayCount(countOf(both.now, "yours"))}` },
        { value: "all", label: "All", text: `All ${sayCount(all)}` },
        { value: "paused", label: "Paused", text: `Paused ${sayCount(countOf(both.now, "paused"))}` },
      ]}
    />
  );
}

function ShownAs({ view, phone }: { view: Page["view"]; phone: boolean }) {
  const overTime = phone ? "By day" : "Timeline";
  return <SegmentedControl label="Shown as" value={view.asList ? "list" : "time"} onChange={(v) => view.onList(v === "list")} options={[{ value: "time", label: overTime, text: overTime }, { value: "list", label: "List", text: "List" }]} />;
}

const Gone = () => <Note>The project in this link no longer exists, or you cannot open it.</Note>;

/** What the list shows in place of its rows, and above them. */
function drawingOf({ here, view: { asList, shown }, both: { list, drawn }, folds, busy }: Page, doing: RowDoing) {
  if (asList) return { rows: list.rows, notes: list.query.data?.project_gone ? <Gone /> : undefined };
  const span = spanAt(shown.by, shown.day, here.zone);
  const { data } = drawn.query;
  return {
    rows: drawn.rows.map((r) => r.schedule),
    notes: <>{data?.project_gone && <Gone />}{data && data.all !== 0 && <TimeBar shown={shown} span={span} here={here} />}</>,
    // The parts have their own order, whatever is searched for.
    ranked: false,
    // Also while there is nothing to draw, so that no columns are offered.
    drawing: data ? <Timeline rows={drawn.rows} more={data} here={here} doing={doing} folds={folds} only={busy.only} onOnly={busy.onOnly} /> : <span />,
    ...(busy.only && { total: busy.schedules, own: [{ id: "minute", label: `Starts ${busy.at}`, onRemove: () => busy.onOnly(false) }] }),
  };
}

/** When automations run, over time or as a list (#3400). */
export function SchedulesPage({ currentPath, onNavigate }: { currentPath: string; onNavigate: Navigate }) {
  const phone = useIsMobile();
  const page = useSchedulesHere(currentPath, onNavigate);
  const { here, segment, view, both: { list, now: read } } = page;
  const views = useListViews("schedules", READY);
  const nameOf = useYou(read.nameOf);
  const { turn, remove, question } = useTurn();
  const writes = useMayWrite();
  const [sheet, setSheet] = useState<{ schedule?: Schedule } | null>(null);
  const selection = useSelection(list.rows, turn);
  const doing: RowDoing = {
    base: baseOf(currentPath),
    writes,
    nameOf,
    go: onNavigate,
    change: (schedule) => setSheet({ schedule }),
    turn: (s, on) => turn([s], on),
    remove: (s) => remove(s, list.rows.filter((o) => o.automation.id === s.automation.id).length - 1),
  };
  return (
    <AutomationsFrame at="schedules" currentPath={currentPath} onNavigate={onNavigate}>
      <ListPage<Schedule>
        {...read}
        all={segment.now === "all" ? read.all : countOf(read, segment.now)}
        title="Schedules"
        within="bar"
        nouns={["schedule", "schedules"]}
        icon={CalendarClock}
        state={segment.shown}
        onState={segment.onShown}
        startSort={{ key: "next_run", dir: "asc" }}
        nameLabel="Automation"
        columns={columnsOf(nameOf, here)}
        rowOf={(s) => rowOf(s, doing, here)}
        wraps
        searchLabel="Search schedules"
        views={views}
        filters={filtersOf(read)}
        parts={<Whose page={page} />}
        layouts={<ShownAs view={view} phone={phone} />}
        action={writes && <Button type="button" onClick={() => setSheet({})}><Plus aria-hidden />New schedule</Button>}
        selection={view.asList ? selection : undefined}
        {...drawingOf(page, doing)}
        {...emptyOf(segment.now, writes, () => segment.onShow("all"))}
      />
      {sheet && <ScheduleSheet automation={sheet.schedule?.automation} schedule={sheet.schedule?.id} onClose={() => setSheet(null)} />}
      {question}
    </AutomationsFrame>
  );
}
