import { useMemo, useState } from "react";
import { SheetButtons } from "../../parts";
import { ChevronDown, ChevronRight, CircleCheck, ListFilter, SquareCheck } from "lucide-react";

import { useAllWork, type WorkItem } from "@/api/portal/hooks/work";
import { PageHeader } from "@/components/patterns/PageHeader";
import { SearchInput } from "@/components/patterns/SearchInput";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { PickManyField } from "@/components/ui/picker";
import { Loading, NotLoaded, Say } from "@/components/ui/say";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Sheet } from "@/components/ui/sheet";
import { useIsMobile } from "@/hooks/useIsMobile";
import { EMPTY_LIST, type ListState } from "@/lib/list";
import type { PickSource } from "@/lib/picker";
import { compareNames } from "@/lib/sortByName";
import { plural, sayCount } from "@/lib/values";
import { cn } from "@/lib/utils";
import type { Navigate } from "../../words";
import { useDesk, type Desk } from "../useDesk";
import { ShowMore } from "../WorkList";
import { today } from "../workWords";
import { fitsMine, groupMine, GROUPS, isNarrowed, isPressing, mineAddress, readMine, type GroupBy, type MineLook } from "./mineWords";
import { MineRow } from "./MineRow";

const MOST = 200;
const FIRST = 20;
const MORE = 50;
const OPEN: ListState = { ...EMPTY_LIST, filters: { person: ["me"], state: ["backlog", "todo", "blocked"] }, sort: { key: "due", dir: "asc" } };
const CLOSED: ListState = { ...EMPTY_LIST, filters: { person: ["me"], state: ["closed"], closed: ["14d"] }, sort: { key: "closed", dir: "desc" } };

type WorkRead = ReturnType<typeof useAllWork>;
const projectsOf = (read: WorkRead) => read.query.data?.projects ?? {};

/** The reader's open and lately closed work, and what of it fits what is looked for. */
function useMine(look: MineLook) {
  const open = useAllWork(OPEN, { perPage: MOST });
  const closed = useAllWork(CLOSED, { perPage: MOST });
  const known = { ...projectsOf(open), ...projectsOf(closed) };
  const mayWrite = (x: WorkItem) => known[x.project]?.can_write ?? false;
  const fits = fitsMine(look);
  const desk = useDesk({ mayWrite, mayArchive: () => false, hides: (x) => x.state !== "closed" && !fits(x) });
  const items = open.rows;
  return {
    open, closed, desk, items, mayWrite,
    isShelved: (x: WorkItem) => known[x.project]?.status === "archived",
    // A row that says why it was not changed stays in sight, whatever is looked for.
    shown: items.filter((x) => fits(x) || desk.refused[x.id]),
    lately: look.late || look.blocked || closed.total === 0 ? undefined : closed.rows.filter(fits),
    loaded: open.load !== "loading" && open.load !== "failed",
  };
}

/** Everything the reader has to do, in all projects: what is late first (#3329). */
export function MyWorkPage({ location, onNavigate }: { location: string; onNavigate: Navigate }) {
  const look = readMine(location);
  const onLook = (next: Partial<MineLook>) => onNavigate(mineAddress({ ...look, ...next }), { replace: true });
  const { open, closed, desk, items, mayWrite, isShelved, shown, lately, loaded } = useMine(look);
  const phone = useIsMobile();
  const narrowed = isNarrowed(look);
  const some = items.length > 0;
  const several = items.length > 1;
  const toolsShown = several || (loaded && narrowed);
  const grouping = <Group value={look.group} onChange={(group) => onLook({ group })} />;
  const row = (x: WorkItem) => <MineRow key={x.id} item={x} can={mayWrite(x)} archived={isShelved(x)} desk={desk} find={look.q} grouped={look.group === "project" && x.state !== "closed"} onNavigate={onNavigate} />;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-3">
      <PageHeader title="My work" subtitle={<Sums items={items} loaded={loaded} total={open.total} />} actions={phone && several && grouping} />
      <NotYet load={open.load} onAgain={open.onAgain} />
      {toolsShown && <Tools look={look} items={items} phone={phone} onLook={onLook} />}
      {narrowed && some && <Narrowed shown={shown.length} all={items.length} onAll={() => onLook({ q: "", late: false, blocked: false, projects: [] })} />}
      {groupMine(shown, look.group).map((g) => <GroupCard key={g.id} title={g.title} late={g.id === "late"} items={g.items} row={row} />)}
      {some ? <NotAll shown={items.length} total={open.total} /> : <NothingOpen loaded={loaded} closed={closed.total > 0} onProjects={() => onNavigate("/projects")} />}
      {lately && <Lately items={lately} row={row} desk={desk} />}
      {desk.sheets}
    </div>
  );
}

const NotAll = ({ shown, total }: { shown: number; total: number }) => total > shown && <p className="text-muted-foreground">These are the {MOST} that are due first, of {sayCount(total)}. The board of a project shows all of its work.</p>;

function NotYet({ load, onAgain }: { load: WorkRead["load"]; onAgain: () => void }) {
  if (load === "loading") return <Card className="px-4 py-1"><Loading label="Loading your work" /></Card>;
  return load === "failed" && <Card className="px-5 py-0"><NotLoaded what="Your work" still="Nothing has changed." onRetry={onAgain} /></Card>;
}

const Narrowed = ({ shown, all, onAll }: { shown: number; all: number; onAll: () => void }) => (
  <p role="status" className="text-muted-foreground">
    {shown > 0 ? `${plural(shown, "item")} shown, ${sayCount(all - shown)} hidden.` : `None of your ${plural(all, "open item")} fits.`}{" "}
    <Button type="button" variant="link" size="text" onClick={onAll}>Show all</Button>
  </p>
);

function NothingOpen({ loaded, closed, onProjects }: { loaded: boolean; closed: boolean; onProjects: () => void }) {
  if (!loaded) return null;
  const toProjects = <Button type="button" variant={closed ? "outline" : "default"} onClick={onProjects}>Look at your projects</Button>;
  return (
    <Card className="px-5 py-0">
      {closed
        ? <Say icon={CircleCheck} title="You are done" actions={toProjects}>You have no open work items.</Say>
        : <Say icon={SquareCheck} title="Nothing is given to you" actions={toProjects}>When someone gives you a work item, it appears here with its day. You can also take one yourself, on the Work page of a project.</Say>}
    </Card>
  );
}

function Sums({ items, loaded, total }: { items: WorkItem[]; loaded: boolean; total: number }) {
  if (!loaded) return null;
  if (items.length === 0) return "Work items assigned to you in any project appear here.";
  const late = items.filter((x) => x.late).length;
  const now = items.filter((x) => x.due === today()).length;
  return <>{sayCount(total)} open{late > 0 && <> · <b className="font-semibold text-destructive">{sayCount(late)} late</b></>}{now > 0 && ` · ${sayCount(now)} due today`}</>;
}

function Group({ value, onChange }: { value: GroupBy; onChange: (value: GroupBy) => void }) {
  return (
    <Select value={value} onValueChange={(v) => onChange(v as GroupBy)}>
      <SelectTrigger aria-label="Group" className="w-auto"><SelectValue /></SelectTrigger>
      <SelectContent align="end">{GROUPS.map((g) => <SelectItem key={g.value} value={g.value}>{g.label}</SelectItem>)}</SelectContent>
    </Select>
  );
}

function Tools({ look, items, phone, onLook }: { look: MineLook; items: WorkItem[]; phone: boolean; onLook: (next: Partial<MineLook>) => void }) {
  const [picking, setPicking] = useState(false);
  const pressing = items.filter(isPressing).length;
  const blocked = items.filter((x) => x.state === "blocked").length;
  const several = new Set(items.map((x) => x.project)).size > 1;
  const quick = (key: "late" | "blocked", label: string, n: number) => (n > 0 || look[key]) && (
    <Button type="button" variant="outline" aria-pressed={look[key]} className="aria-pressed:border-primary aria-pressed:bg-accent aria-pressed:text-accent-foreground" onClick={() => onLook({ [key]: !look[key] })}>{label} <span className="font-normal text-muted-foreground">{sayCount(n)}</span></Button>
  );
  return (
    <div role="search" className="flex flex-wrap items-center gap-2">
      <SearchInput type="search" className="min-w-0 max-md:w-full md:w-80" placeholder="Find in your work" aria-label="Find in your work by title, number, project or epic" value={look.q} onChange={(e) => onLook({ q: e.target.value })} />
      {quick("late", "Late or today", pressing)}
      {quick("blocked", "Blocked", blocked)}
      {(several || look.projects.length > 0) && <Button type="button" variant="outline" className="max-md:flex-1" onClick={() => setPicking(true)}>{!phone && <ListFilter aria-hidden />}Projects{look.projects.length > 0 && <b>{look.projects.length}</b>}</Button>}
      {!phone && <span className="ml-auto"><Group value={look.group} onChange={(group) => onLook({ group })} /></span>}
      {picking && <ProjectsSheet items={items} chosen={look.projects} onClose={() => setPicking(false)} onChosen={(projects) => { setPicking(false); onLook({ projects }); }} />}
    </div>
  );
}

function ProjectsSheet({ items, chosen, onClose, onChosen }: { items: WorkItem[]; chosen: string[]; onClose: () => void; onChosen: (projects: string[]) => void }) {
  const [now, setNow] = useState(chosen);
  const source = useMemo((): PickSource => {
    const names = [...new Map(items.map((x) => [x.project, x.project_name]))].sort((a, b) => compareNames(a[1], b[1]));
    return { word: ["project", "projects"], placeholder: "Find a project", items: names.map(([id, name]) => ({ id, name, detail: plural(items.filter((x) => x.project === id).length, "open item") })) };
  }, [items]);
  return (
    <Sheet open kind="small" title="Which projects?" dirty={false} onClose={onClose} onSubmit={() => onChosen(now)} footer={<SheetButtons onClose={onClose}>Show</SheetButtons>}>
      <PickManyField label="Projects" help="Only projects where you have open work items." source={source} known={source.items ?? []} value={now} onChange={setNow} />
    </Sheet>
  );
}

function GroupCard({ title, late, items, row }: { title: string; late: boolean; items: WorkItem[]; row: (x: WorkItem) => React.ReactNode }) {
  const [n, setN] = useState(FIRST);
  return (
    <Card role="region" aria-label={title} className="gap-0 px-3.5 pt-2 pb-1">
      <h2 className={cn("pb-1.5 font-semibold", late && "text-destructive")}>{title} <span className="font-normal text-muted-foreground">{sayCount(items.length)}</span></h2>
      <ul className="grid grid-cols-[minmax(0,1fr)]">{items.slice(0, n).map(row)}</ul>
      <ShowMore left={items.length - n} onMore={() => setN(n + MORE)} />
    </Card>
  );
}

function Lately({ items, row, desk }: { items: WorkItem[]; row: (x: WorkItem) => React.ReactNode; desk: Desk }) {
  const [open, setOpen] = useState(false);
  const [n, setN] = useState(FIRST);
  const Fold = open ? ChevronDown : ChevronRight;
  if (items.length === 0) return null;
  const shown = open ? items.slice(0, n) : items.filter((x) => desk.refused[x.id]);
  return (
    <Card role="region" aria-label="Closed in the last 14 days" className="gap-0 px-3.5 py-1">
      <h2><Button type="button" variant="ghost" className="-ml-2 px-2 font-semibold" aria-expanded={open} onClick={() => setOpen(!open)}><Fold aria-hidden />Closed in the last 14 days <span className="font-normal text-muted-foreground">{sayCount(items.length)}</span></Button></h2>
      {shown.length > 0 && <ul className="grid grid-cols-[minmax(0,1fr)]">{shown.map(row)}</ul>}
      {open && <ShowMore left={items.length - n} onMore={() => setN(n + MORE)} />}
    </Card>
  );
}
