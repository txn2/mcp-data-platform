import { CircleDot, Lock } from "lucide-react";

import type { ServerList } from "@/api/list";
import { useHomeList } from "@/api/portal/hooks/homeList";
import { WORK, type WorkItem } from "@/api/portal/hooks/work";
import { mineAddress } from "@/pages/projects/work/mine/mineWords";
import { sayDay, today } from "@/pages/projects/work/workWords";
import { toWork } from "@/pages/projects/words";
import { plural } from "@/lib/values";
import { Row, Rows } from "../Part";
import type { Widget } from "./contract";

const DUE: Record<string, string[]> = { today: ["late", "today"], week: ["late", "today", "7d"], all: [] };
const NONE: Record<string, string> = { today: "No work is overdue or due today.", week: "No work is due in the next 7 days.", all: "No open work is assigned to you." };
const DAY = 86_400_000;
/** From here on a day is said with its year, when that is another one. */
const FAR = 180;

/** "2 days late" in red, "Today" in bold, "Tomorrow", "Dec 30", "No due date". */
function Due({ day }: { day?: string }) {
  if (!day) return <>No due date</>;
  const far = (Date.parse(day) - Date.parse(today())) / DAY;
  if (far < 0) return <span className="text-destructive">{plural(-far, "day")} late</span>;
  if (far === 0) return <b className="font-semibold text-foreground">Today</b>;
  if (far === 1) return <>Tomorrow</>;
  return <>{sayDay(day, far < FAR ? new Date(`${day}T12:00:00`) : undefined)}</>;
}

/** "Blocked: waiting for the tills", or the work item it waits for. */
function sayBlocked({ blocked_by: by, blocked_reason: why }: WorkItem): string {
  if (by) return `Blocked by ${by.reference}, ${by.title}`;
  return why ? `Blocked: ${why}` : "Blocked: the blocking item was deleted";
}

/** The open work items assigned to the reader, the most urgent first (#3656). */
export const work: Widget<ServerList<WorkItem>> = {
  useRead: ({ show, project, n }, on) =>
    useHomeList<WorkItem>({
      section: WORK,
      path: "/work/list",
      query: [
        ["f.person", "me"],
        ...["backlog", "todo", "blocked"].map((state): [string, string] => ["f.state", state]),
        ...DUE[String(show)]!.map((due): [string, string] => ["f.due", due]),
        ...(project ? [["f.project", String(project)] as [string, string]] : []),
        ["sort", "due"],
        ["per_page", Number(n)],
      ],
      on,
    }),
  count: ({ items }) => items.length,
  link: { label: "All my work", to: mineAddress({ q: "", late: false, blocked: false, projects: [], group: "day" }) },
  none: ({ show }) => NONE[String(show)]!,
  Show: ({ data, onNavigate }) => (
    <Rows>
      {data.items.map((x) => (
        <Row
          key={x.id}
          icon={x.state === "blocked" ? Lock : CircleDot}
          name={x.title}
          line={`${x.reference} · ${x.project_name}`}
          note={x.state === "blocked" && <span className="line-clamp-2 text-sm wrap-anywhere text-warn">{sayBlocked(x)}</span>}
          end={<Due day={x.due} />}
          to={toWork(x.project, x.reference)}
          onNavigate={onNavigate}
        />
      ))}
    </Rows>
  ),
};
