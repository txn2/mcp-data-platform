import { RotateCcw, Trash2 } from "lucide-react";

import type { MapRegion } from "@/api/admin/hooks/mapRegions";
import { ActionMenu } from "@/components/ui/action-menu";
import { ProgressBar } from "@/components/ui/job";
import { Status } from "@/components/ui/status";
import { formatBytes } from "@/lib/format";
import type { Tone } from "@/lib/status";
import { sayDetail } from "./area";

const WORDS: Record<MapRegion["state"], { word: string; tone: Tone }> = {
  ready: { word: "Ready", tone: "ok" },
  fetching: { word: "Downloading", tone: "go" },
  queued: { word: "Waiting to download", tone: "wait" },
  failed: { word: "Not downloaded", tone: "bad" },
};

const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

/** The day a map was made: the source writes "20261202". */
export function sayBuild(build: string | undefined): string {
  if (!build) return "Not available yet";
  const [, year, month, day] = /^(\d{4})-?(\d{2})-?(\d{2})/.exec(build) ?? [];
  return year ? `${MONTHS[Number(month) - 1]} ${Number(day)}, ${year}` : build;
}

const share = (r: MapRegion) => (r.total_bytes > 0 ? Math.min(100, (r.progress_bytes / r.total_bytes) * 100) : null);

/** Why it cannot be fetched again now, or undefined. */
function whyNot(r: MapRegion, on: boolean): string | undefined {
  if (r.origin === "upload") return "This is your own file";
  if (r.state === "fetching" || r.state === "queued") return "The region is being downloaded";
  return on ? undefined : "Streets are turned off";
}

function factsOf({ archive, max_zoom }: MapRegion): [string, string][] {
  const zoom = archive?.max_zoom ?? max_zoom;
  return [["Map data from", sayBuild(archive?.build)], ["Size", archive ? formatBytes(archive.size_bytes) : "Not available yet"], ["Level of detail", `${zoom}, ${sayDetail(zoom)}`]];
}

function Standing({ region: r }: { region: MapRegion }) {
  const done = share(r);
  const older = r.state === "failed" && r.archive;
  const fetching = r.state === "fetching";
  return (
    <>
      <div className="flex flex-wrap items-center gap-x-2.5">
        <b>{r.name}</b>
        <Status word={older ? "Not updated" : WORDS[r.state].word} tone={WORDS[r.state].tone} />
        {fetching && <span className="text-muted-foreground">{done === null ? "reading the source" : `${Math.round(done)}%`}</span>}
      </div>
      {fetching && <ProgressBar share={done} label={`Download progress of ${r.name}`} className="max-w-100" />}
    </>
  );
}

/** One region: whether maps have streets there, how old they are, and what to do when they are not. */
export function RegionRow({ region: r, on, still, onRefresh, onDelete }: { region: MapRegion; on: boolean; still: boolean; onRefresh: () => void; onDelete: () => void }) {
  return (
    <li aria-label={r.name} className="grid grid-cols-[minmax(0,1fr)_auto] gap-x-4 gap-y-2 border-t py-3 last:pb-0 @2xl:grid-cols-[minmax(0,1fr)_17rem_auto]">
      <div className="grid min-w-0 content-start gap-1 wrap-anywhere">
        <Standing region={r} />
        {r.state === "failed" && <Why region={r} />}
        {r.origin === "upload" && <p className="text-xs text-muted-foreground">Your own file. To update it, upload a new file with the same name to the bucket.</p>}
      </div>
      <dl className="max-w-100 col-start-1 row-start-2 grid content-start gap-0.5 text-xs @2xl:col-start-2 @2xl:row-start-1">
        {factsOf(r).map(([label, value]) => <div key={label} className="flex flex-wrap justify-between gap-x-3"><dt className="text-muted-foreground">{label}</dt><dd>{value}</dd></div>)}
      </dl>
      {!still && (
        <ActionMenu
          label={`More actions for ${r.name}`}
          groups={[[{ id: "refresh", label: r.state === "failed" ? "Try again" : "Refresh", icon: RotateCcw, hint: "Downloads the latest map", reason: whyNot(r, on), onSelect: onRefresh }]]}
          destructive={[{ id: "delete", label: "Delete…", icon: Trash2, onSelect: onDelete }]}
        />
      )}
    </li>
  );
}

const Why = ({ region: r }: { region: MapRegion }) => <p>{r.archive ? "The previous version is still in use." : "Maps show no streets in this region."} {r.error}</p>;
