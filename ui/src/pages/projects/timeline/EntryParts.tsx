import { useState } from "react";
import { ChevronDown, ChevronRight } from "lucide-react";
import { useTimelineRuns, type TimelineEntry, type TimelineRunDay } from "@/api/portal/hooks/projectTimeline";
import { Badge } from "@/components/ui/badge";
import { inApp } from "@/lib/inApp";
import { runStatusLabel, runStatusVariant } from "@/pages/scripts/runFormat";
import { errorText } from "../projectFormat";
import { timeLabel } from "./timelineWords";

// The parts of an entry the side panel and the log share (#3159). A note is
// what someone wrote: it is shown as text.

type Nav = (path: string) => void;

/** OpenLink opens where an entry happened. */
export function OpenLink({ entry, onNavigate }: { entry: TimelineEntry; onNavigate: Nav }) {
  if (!entry.path || entry.runs) return null;
  return (
    <button type="button" className="text-left text-sm text-primary hover:underline" aria-label={`Open ${entry.link ?? ""}: ${entry.summary}`} onClick={() => onNavigate(inApp(entry.path))}>
      Open {entry.link}
    </button>
  );
}

/** Summary is an entry's line with the item's name in bold. */
export function Summary({ entry }: { entry: TimelineEntry }) {
  const { summary, name } = entry;
  const at = name ? (summary.startsWith(name) ? 0 : summary.lastIndexOf(name)) : -1;
  if (!name || at < 0) return <>{summary}</>;
  const rest = summary.slice(at + name.length);
  return (
    <>
      {summary.slice(0, at)}
      <strong className="font-semibold">{name}</strong>
      <FailedWords text={rest} failed={entry.runs?.failed ?? 0} />
    </>
  );
}

function FailedWords({ text, failed }: { text: string; failed: number }) {
  const words = `${failed} failed`;
  if (!failed || !text.endsWith(words)) return <>{text}</>;
  return (
    <>
      {text.slice(0, -words.length)}
      <span className="text-destructive">{words}</span>
    </>
  );
}

/** Labels says what else a reader is told of an entry: its project, and that it came before the link. */
export function Labels({ entry, project }: { entry: TimelineEntry; project: string }) {
  return (
    <>
      {entry.project !== project && <Badge variant="outline">{entry.project_name}</Badge>}
      {entry.before_link && <Badge variant="muted">Before it joined the project</Badge>}
    </>
  );
}

/** RunRow is one automation's runs of a day, which opens to each of them. */
export function RunRow({ entry, project, sub, onNavigate }: { entry: TimelineEntry & { runs: TimelineRunDay }; project: string; sub: boolean; onNavigate: Nav }) {
  const [open, setOpen] = useState(false);
  const Icon = open ? ChevronDown : ChevronRight;
  return (
    <div>
      <button type="button" aria-expanded={open} className="flex items-start gap-1 text-left" onClick={() => setOpen(!open)}>
        <Icon className="mt-0.5 size-3.5 shrink-0" aria-hidden="true" />
        <span>
          <Summary entry={entry} />
        </span>
      </button>
      {open && <RunsOfDay day={entry.runs} project={project} sub={sub} onNavigate={onNavigate} />}
    </div>
  );
}

/** How many of a day's runs show before the rest are asked for. */
const FIRST = 5;

function RunsOfDay({ day, project, sub, onNavigate }: { day: TimelineRunDay; project: string; sub: boolean; onNavigate: Nav }) {
  const { data, error } = useTimelineRuns(project, day, sub);
  const [all, setAll] = useState(false);
  if (error) return <p className="pl-5 text-xs text-destructive">{errorText(error, "the runs could not be read")}</p>;
  if (!data) return <p className="pl-5 text-xs text-muted-foreground">Loading…</p>;
  const shown = all ? data.runs : data.runs.slice(0, FIRST);
  return (
    <ul className="space-y-1 pt-1.5 pl-5 text-xs">
      {shown.map((r) => (
        <li key={r.id} className="flex flex-wrap items-center gap-2">
          <span className="w-16">{timeLabel(r.at)}</span>
          <Badge variant={runStatusVariant(r.status)}>{runStatusLabel(r.status)}</Badge>
          <button type="button" className="text-primary hover:underline" onClick={() => onNavigate(inApp(r.path))}>
            Open run
          </button>
        </li>
      ))}
      {!all && data.runs.length > FIRST && (
        <li>
          <button type="button" className="text-primary hover:underline" onClick={() => setAll(true)}>
            {data.total > data.runs.length ? `Show the latest ${data.runs.length} of ${data.total}` : `Show all ${data.total}`}
          </button>
        </li>
      )}
    </ul>
  );
}

/** hasRuns tells a run row from a change. */
export const hasRuns = (e: TimelineEntry): e is TimelineEntry & { runs: TimelineRunDay } => !!e.runs;
