import { useMemo, useState } from "react";
import { useQueries } from "@tanstack/react-query";
import { CalendarDays, CircleDot, UserPlus, X } from "lucide-react";

import { projectPeople, STATES_THAT_ASK, type WorkItem, type WorkOutcome, type WorkPatch, type WorkState } from "@/api/portal/hooks/work";
import { Button, IconButton } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { RadioField } from "@/components/ui/choice-field";
import { DateField } from "@/components/ui/date-field";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField } from "@/components/ui/text-field";
import type { PickItem, PickSource } from "@/lib/picker";
import { plural, sayCount } from "@/lib/values";
import { SheetButtons } from "../projects/parts";
import { QuickDays } from "../projects/work/DeskSheets";
import { useMe } from "../projects/work/usePeople";
import { nearDay, REASON_MAX, short, stateOf, STATES } from "../projects/work/workWords";
import { MOST, useBulk, type NotChanged } from "./useBulk";

type Ask = "who" | "due" | "blocked" | "closed";

/** What is chosen, what can be done with all of it at once, and what could not be. */
export function Bulk({ items, onChosen }: { items: WorkItem[]; onChosen: (ids: string[]) => void }) {
  const { send, busy, left, onDismiss } = useBulk(items, onChosen);
  const [ask, setAsk] = useState<Ask | null>(null);
  const [failure, setFailure] = useState("");
  const close = () => { setAsk(null); setFailure(""); };
  const save = (patch: WorkPatch, did: string) => {
    setFailure("");
    send(patch, did).then(close, (e: Error) => setFailure(e.message));
  };
  const onState = (state: WorkState) => (STATES_THAT_ASK.includes(state) ? setAsk(state as Ask) : save({ state }, `moved to ${stateOf(state).title}`));
  const sheet = { items, busy, failure, onSave: save, onClose: close };
  return (
    <>
      <Left left={left} onDismiss={onDismiss} />
      {items.length > 0 && <Bar items={items} busy={busy} failure={ask ? "" : failure} onAsk={setAsk} onState={onState} onClear={() => onChosen([])} onFewer={() => onChosen(items.slice(0, MOST).map((x) => x.id))} />}
      {ask === "who" && <WhoSheet {...sheet} />}
      {ask === "due" && <DueSheet {...sheet} />}
      {ask === "blocked" && <WaitSheet {...sheet} />}
      {ask === "closed" && <CloseSheet {...sheet} />}
    </>
  );
}

const projectsOf = (items: WorkItem[]) => [...new Set(items.map((x) => x.project))];

function Bar({ items, busy, failure, onAsk, onState, onClear, onFewer }: {
  items: WorkItem[];
  busy: boolean;
  failure: string;
  onAsk: (ask: Ask) => void;
  onState: (state: WorkState) => void;
  onClear: () => void;
  onFewer: () => void;
}) {
  const projects = projectsOf(items).length;
  const over = items.length > MOST;
  const off = busy || over;
  return (
    <div role="region" aria-label="Change the selected items" className="sticky bottom-0 z-10 flex flex-wrap items-center gap-2 rounded-lg border border-primary bg-card px-3 py-2 shadow-lg">
      <b role="status" className="mr-1 font-semibold max-md:basis-full">{sayCount(items.length)} selected{projects > 1 && ` in ${sayCount(projects)} projects`}</b>
      <Button type="button" variant="outline" className="max-md:flex-1" disabled={off} onClick={() => onAsk("who")}><UserPlus aria-hidden />Assign</Button>
      <DropdownMenu>
        <DropdownMenuTrigger asChild><Button type="button" variant="outline" className="max-md:flex-1" disabled={off}><CircleDot aria-hidden />Status</Button></DropdownMenuTrigger>
        <DropdownMenuContent align="start" className="w-52">
          {STATES.map((s) => <DropdownMenuItem key={s.id} onSelect={() => onState(s.id)}><s.icon aria-hidden className={s.look} />{s.title}{STATES_THAT_ASK.includes(s.id) && "…"}</DropdownMenuItem>)}
        </DropdownMenuContent>
      </DropdownMenu>
      <Button type="button" variant="outline" className="max-md:flex-1" disabled={off} onClick={() => onAsk("due")}><CalendarDays aria-hidden />Due date</Button>
      {over && <span className="text-muted-foreground">Up to {MOST} can be changed at a time. <Button type="button" variant="link" size="text" onClick={onFewer}>Keep the first {MOST}</Button></span>}
      {failure && <span role="alert" className="text-destructive">The items could not be changed. {failure}</span>}
      <Button type="button" variant="ghost" className="ml-auto max-md:basis-full" disabled={busy} onClick={onClear}>Clear selection</Button>
    </div>
  );
}

/** The items a change left as they were, each with why. They stay selected. */
function Left({ left, onDismiss }: { left: NotChanged[]; onDismiss: () => void }) {
  if (left.length === 0) return null;
  return (
    <Card role="region" aria-label="Not changed" className="gap-1.5 px-3.5 py-2.5">
      <div className="flex items-start gap-2">
        <h2 role="alert" className="min-w-0 flex-1 pt-1 font-semibold">{plural(left.length, "item was", "items were")} not changed</h2>
        <IconButton label="Close" onClick={onDismiss}><X aria-hidden /></IconButton>
      </div>
      <ul className="grid max-h-60 grid-cols-[minmax(0,1fr)] gap-1 overflow-y-auto" tabIndex={0} aria-label="Items that were not changed">
        {left.map(({ item, reason }) => <li key={item.id} className="wrap-anywhere"><span className="text-muted-foreground">{item.reference}</span> {short(item.title)} <span className="text-warn">{reason}</span></li>)}
      </ul>
    </Card>
  );
}

interface SheetProps {
  items: WorkItem[];
  busy: boolean;
  failure: string;
  onSave: (patch: WorkPatch, did: string) => void;
  onClose: () => void;
}

const about = (items: WorkItem[]) => (items.length === 1 ? `“${short(items[0]!.title)}”` : `${sayCount(items.length)} selected items`);
const failed = (text: string) => text && <Note tone="error" title="The items could not be changed">{text}</Note>;

/** Everyone who is on the team of one of the projects, the reader first. */
function useTeams(items: WorkItem[]): PickSource {
  const me = useMe();
  const projects = projectsOf(items);
  const reads = useQueries({ queries: projects.map(projectPeople) });
  const failure = reads.find((r) => r.isError);
  const loading = reads.some((r) => r.isPending);
  const teams = reads.map((r) => r.data?.people ?? []);
  const people = new Map<string, { name: string; on: number }>();
  for (const p of teams.flat()) people.set(p.email, { name: people.get(p.email)?.name || p.name || p.email, on: (people.get(p.email)?.on ?? 0) + 1 });
  const isMe = (email: string) => email.toLowerCase() === me;
  const detail = (email: string, on: number) => {
    const where = on < projects.length ? `On the team of ${sayCount(on)} of the ${sayCount(projects.length)} projects` : "";
    return [isMe(email) && "You", where].filter(Boolean).join(" · ") || email;
  };
  const found = [...people].sort((a, b) => Number(isMe(b[0])) - Number(isMe(a[0])) || b[1].on - a[1].on).map(([email, { name, on }]): PickItem => ({ id: email, name, email, detail: detail(email, on) }));
  return { word: ["person", "people"], placeholder: "Search people", items: found, total: found.length, loading, failed: Boolean(failure), onRetry: () => void failure?.refetch() };
}

function WhoSheet({ items, busy, failure, onSave, onClose }: SheetProps) {
  const source = useTeams(items);
  const choose = (id: string | null) => {
    const p = source.items?.find((i) => i.id === id);
    if (p) onSave({ assignee: p.id }, `assigned to ${p.detail?.startsWith("You") ? "you" : p.name}`);
  };
  return (
    <Sheet
      open kind="small" title="Assign to" about={about(items)} dirty={false} busy={busy} onClose={onClose} failure={failed(failure)}
      footer={<><Button type="button" variant="outline" disabled={busy} onClick={onClose}>Cancel</Button><Button type="button" variant="outline" disabled={busy} onClick={() => onSave({ assignee: "" }, "assigned to nobody")}>Not assigned</Button></>}
    >
      <PickOneField label="Assignee" help="Your selection is saved immediately." source={source} value={null} onChange={choose} />
    </Sheet>
  );
}

function DueSheet({ items, busy, failure, onSave, onClose }: SheetProps) {
  const [day, setDay] = useState("");
  return (
    <Sheet
      open kind="small" title="Set due date" about={about(items)} dirty={day !== ""} busy={busy} onClose={onClose} failure={failed(failure)}
      onSubmit={() => onSave({ due: day }, `due ${nearDay(day)}`)}
      footer={<><Button type="button" variant="outline" disabled={busy} onClick={() => onSave({ due: "" }, "left without a due date")}>No due date</Button><SheetButtons busy={busy} onClose={onClose}>Save</SheetButtons></>}
    >
      <DateField label="Due date" required value={day} onChange={setDay} />
      <QuickDays onChoose={setDay} />
    </Sheet>
  );
}

function WaitSheet({ items, busy, failure, onSave, onClose }: SheetProps) {
  const [why, setWhy] = useState("");
  return (
    <Sheet
      open kind="small" title="Reason for blocking" about={about(items)} dirty={why !== ""} busy={busy} onClose={onClose} failure={failed(failure)}
      onSubmit={() => onSave({ state: "blocked", blocked_reason: why.trim() }, "moved to Blocked")}
      footer={<SheetButtons busy={busy} onClose={onClose}>Move to Blocked</SheetButtons>}
    >
      <TextAreaField label={items.length > 1 ? "What are they waiting for?" : "What is it waiting for?"} help="The reason is visible to everyone on the project." required missing="Enter a reason." max={REASON_MAX} rows={3} value={why} onChange={setWhy} />
    </Sheet>
  );
}

function CloseSheet({ items, busy, failure, onSave, onClose }: SheetProps) {
  const [outcome, setOutcome] = useState<WorkOutcome>("done");
  const options = useMemo(() => [{ value: "done" as const, label: "Done", help: "The work is finished." }, { value: "dropped" as const, label: "Dropped", help: "The work is no longer needed." }], []);
  return (
    <Sheet
      open kind="small" title={items.length > 1 ? "Close work items" : "Close work item"} about={about(items)} dirty={false} busy={busy} onClose={onClose} failure={failed(failure)}
      onSubmit={() => onSave({ state: "closed", outcome }, `closed as ${outcome}`)}
      footer={<SheetButtons busy={busy} onClose={onClose}>Move to Closed</SheetButtons>}
    >
      <RadioField label="Outcome" value={outcome} onChange={setOutcome} options={options} />
    </Sheet>
  );
}
