import { X } from "lucide-react";
import { useTimeline, type TimelineEntry, type TimelineQuery } from "@/api/portal/hooks/projectTimeline";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { errorText } from "../projectFormat";
import type { Opened } from "./chartModel";
import { hasRuns, Labels, OpenLink, RunRow, Summary } from "./EntryParts";
import { dayLabel, spanLabel, timeLabel, whoLabel } from "./timelineWords";

interface Props {
  project: string;
  opened: Opened;
  /** Who and what the drawing is narrowed to, which its entries are too. */
  within: Pick<TimelineQuery, "person" | "sub">;
  onNavigate: (path: string) => void;
  onClose: () => void;
}

// TimelinePanel is the entries a mark of the drawing stands for (#3159), newest
// first, each with the link to where it happened.
export function TimelinePanel({ project, opened, within, onNavigate, onClose }: Props) {
  const { data, error, hasNextPage, fetchNextPage, isFetchingNextPage } = useTimeline(project, { ...opened.query, ...within });
  const entries = data?.pages.flatMap((p) => p.entries) ?? [];
  const days = spanLabel(opened.query.from!, opened.query.to!).includes(" to ");
  return (
    <section aria-label={opened.title} className="space-y-3 rounded-xl border bg-card p-4">
      <div className="flex items-center gap-2">
        <h2 className="text-[15px] font-semibold">{opened.title}</h2>
        {opened.count > 1 && <Badge variant="muted">{opened.count}</Badge>}
        <Button type="button" variant="ghost" size="icon-sm" className="ml-auto" aria-label="Close" onClick={onClose}>
          <X />
        </Button>
      </div>
      {error && <p className="text-sm text-destructive">{errorText(error, "the entries could not be read")}</p>}
      {!data && !error && <p className="text-sm text-muted-foreground">Loading…</p>}
      {entries.map((e) => (
        <PanelEntry key={e.id} entry={e} project={project} sub={!!within.sub} day={days || opened.title === "Rollback"} onNavigate={onNavigate} />
      ))}
      {hasNextPage && (
        <Button type="button" variant="outline" size="sm" disabled={isFetchingNextPage} onClick={() => void fetchNextPage()}>
          Show more
        </Button>
      )}
    </section>
  );
}

function PanelEntry({ entry, project, sub, day, onNavigate }: { entry: TimelineEntry; project: string; sub: boolean; day: boolean; onNavigate: (path: string) => void }) {
  const when = hasRuns(entry) ? "All day" : `${day ? `${dayLabel(entry.at)}, ` : ""}${timeLabel(entry.at)}`;
  const who = whoLabel(entry);
  return (
    <div className="space-y-0.5 border-t pt-2.5 text-sm break-words">
      <div>{hasRuns(entry) ? <RunRow entry={entry} project={project} sub={sub} onNavigate={onNavigate} /> : <Summary entry={entry} />}</div>
      <div className="text-xs text-muted-foreground">{who ? `${when} · ${who}` : when}</div>
      {entry.note && <div className="text-xs">{entry.note}</div>}
      <div className="flex flex-wrap gap-1.5 empty:hidden">
        <Labels entry={entry} project={project} />
      </div>
      <OpenLink entry={entry} onNavigate={onNavigate} />
    </div>
  );
}
