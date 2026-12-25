import type { ScanStanding } from "@/api/admin/hooks/catalogScans";
import { ProgressBar } from "@/components/ui/job";
import { Note } from "@/components/ui/say";
import { ItemLink } from "@/components/ui/values";
import { inBase } from "@/lib/inApp";
import { sayCount, sayDuration } from "@/lib/values";
import { tabPath } from "../address";
import type { Navigate } from "../CatalogTabs";
import { sayMoment, sayNext } from "../words";
import type { Scanning } from "./useScanning";

/** "The last scan started today at 1:55 PM and took 2 min. The next one starts today at 7:55 PM." */
function sayLast({ started_at: from, finished_at: to, next_at: next }: ScanStanding["state"]): string {
  if (!from) return "No scan has run yet. The first one starts within a minute.";
  const took = to ? new Date(to).getTime() - new Date(from).getTime() : -1;
  return `The last scan started ${sayMoment(new Date(from))}${took >= 0 ? ` and took ${sayDuration(took)}` : ""}. ${sayNext(next)}`;
}

function Running({ running }: { running: NonNullable<ScanStanding["running"]> }) {
  const { everything, finished, total } = running;
  return (
    <div role="status" className="grid gap-1.5 rounded-lg border bg-card px-3.5 py-3">
      <b>{everything ? "All connections are being scanned" : total === 1 ? "One connection is being scanned" : `${sayCount(total)} connections are being scanned`}</b>
      {everything && (
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
          <ProgressBar share={(finished / total) * 100} label="Connections scanned" className="max-w-80" />
          <span>{sayCount(finished)} of {sayCount(total)} are finished</span>
        </div>
      )}
      <span className="text-muted-foreground">You can leave this page. The scan goes on.</span>
    </div>
  );
}

/** Above the list: how far the scan is, or when the last one was and when the next one is. */
export function ScanNotes({ answer, scanning, onNavigate }: { answer: ScanStanding; scanning: Scanning; onNavigate: Navigate }) {
  if (scanning.running) return <Running running={scanning.running} />;
  const settings = tabPath("settings");
  return (
    <div className="grid gap-2">
      {scanning.failed && <Note tone="error"><b>The scan was not started.</b> {scanning.failed.why}</Note>}
      <p className="text-muted-foreground">{sayLast(answer.state)} <ItemLink name="Change how often" href={inBase(settings)} onOpen={() => onNavigate(settings)} /></p>
    </div>
  );
}
