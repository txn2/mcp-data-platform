import { useState } from "react";
import { CalendarClock, Layers } from "lucide-react";

import type { TimelinePlanned } from "@/api/portal/hooks/projectTimeline";
import { PersonName } from "@/components/patterns/Person";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { compareOrdinal } from "@/lib/sortByName";
import { inApp } from "@/lib/inApp";
import { plural, sayCount } from "@/lib/values";
import { DateIcon } from "../dates/DateList";
import { LinkTo } from "../parts";
import { toProject, type Navigate } from "../words";
import { toUndated } from "../../work/address";
import { capital, nearDay, sayDay, today } from "../work/workWords";
import { StateIcon } from "./Planned";

interface Next {
  id: string;
  day: string;
  icon: React.ReactNode;
  name: string;
  /** "due", "starts", "ends". A date of the project needs no word. */
  what?: string;
  path?: string;
  who?: string;
  /** The project it is in, where that is another one. */
  of?: string;
}

/** Each day after today on which something starts, is due or is planned for, the soonest first. */
function nextOf({ lines, dates }: TimelinePlanned, project: string): Next[] {
  const now = today();
  const all: Next[] = [
    ...lines.filter((x) => !x.closed && x.state !== "closed").flatMap((x) => {
      const icon = x.kind === "epic" ? <Layers aria-hidden className="size-4 text-muted-foreground" /> : <StateIcon state={x.state!} />;
      const one = { icon, name: x.title, path: x.path, who: x.assignee, of: x.project === project ? undefined : x.project_name };
      return [{ ...one, id: `${x.id}:start`, day: x.start ?? "", what: "starts" }, { ...one, id: `${x.id}:due`, day: x.due ?? "", what: "due" }];
    }),
    ...dates.flatMap((d) => {
      const one = { icon: <DateIcon date={d} />, name: d.name, path: `/portal${toProject(d.project, "/details")}`, of: d.project === project ? undefined : d.project_name };
      return d.last ? [{ ...one, id: `${d.id}:first`, day: d.first, what: "starts" }, { ...one, id: `${d.id}:last`, day: d.last, what: "ends" }] : [{ ...one, id: d.id, day: d.first }];
    }),
  ];
  return all.filter((x) => x.day >= now).sort((a, b) => compareOrdinal(a.day, b.day));
}

const FEW = 8;

/** On a phone all of a row is pressed, and a row is as high as a finger. */
const ROW = "grid grid-cols-[5.5rem_1rem_minmax(0,1fr)] items-start gap-2 py-1.5 max-md:relative max-md:min-h-11.25 max-md:content-center";
const IN_ROW = "wrap-anywhere max-md:min-h-0 max-md:after:absolute max-md:after:inset-0 max-md:after:content-['']";

/** What a row says after its name: what happens that day, whose it is, and in which project. */
const About = ({ x }: { x: Next }) => (
  <>
    {x.what && <span className="text-muted-foreground">{x.what}</span>}
    {(x.who || x.of) && <span className="text-xs text-muted-foreground">{x.who && <PersonName email={x.who} />}{x.who && x.of && ", "}{x.of}</span>}
  </>
);

/** Open work that stands on no day, as a link to it. */
function Undated({ planned: { undated, undated_in: undatedIn }, project, onNavigate }: { planned: TimelinePlanned; project: string; onNavigate: Navigate }) {
  if (undated === 0) return null;
  const here = (undatedIn ?? [project]).every((id) => id === project);
  const to = here ? `${toProject(project, "/work")}?view=list&due=undated` : toUndated(undatedIn ?? []);
  return <p className="text-muted-foreground"><LinkTo to={to} onNavigate={onNavigate} className="inline text-link max-md:min-h-0">{plural(undated, "open work item")}</LinkTo> {undated === 1 ? "has" : "have"} no dates.</p>;
}

/** What is next, above what happened (#3594). */
export function ComingUp({ planned, project, onNavigate }: { planned: TimelinePlanned; project: string; onNavigate: Navigate }) {
  const [whole, setWhole] = useState(false);
  const all = nextOf(planned, project);
  if (all.length === 0 && planned.undated === 0) return null;
  const shown = whole ? all : all.slice(0, FEW);
  return (
    <Card role="region" aria-label="Coming up" className="gap-2 px-3.5 py-3">
      <h2 className="font-semibold">Coming up {all.length > 0 && <span className="text-xs font-normal text-muted-foreground">{sayCount(all.length)}</span>}</h2>
      {all.length === 0 && <p className="flex items-center gap-2 text-muted-foreground"><CalendarClock aria-hidden className="size-4 shrink-0" />Nothing is planned in this period.</p>}
      <ul className="grid divide-y">
        {shown.map((x) => (
          <li key={x.id} className={ROW}>
            <span className="text-muted-foreground" title={sayDay(x.day)}>{capital(nearDay(x.day))}</span>
            <span className="mt-0.5">{x.icon}</span>
            <span className="flex min-w-0 flex-wrap items-baseline gap-x-1.5">
              <LinkTo to={inApp(x.path!)} onNavigate={onNavigate} className={IN_ROW}>{x.name}</LinkTo>
              <About x={x} />
            </span>
          </li>
        ))}
      </ul>
      {all.length > FEW && <p><Button type="button" variant="link" className="-ml-1 px-1" onClick={() => setWhole(!whole)}>{whole ? "Show fewer" : `Show all ${sayCount(all.length)}`}</Button></p>}
      <Undated planned={planned} project={project} onNavigate={onNavigate} />
    </Card>
  );
}
