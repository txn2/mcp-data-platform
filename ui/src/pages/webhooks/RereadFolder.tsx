import { useState } from "react";
import { RotateCcw } from "lucide-react";
import { useRereadWebhookFolder } from "@/api/admin/hooks";
import type { WebhookReread, WebhookRereadCounts, WebhookSource } from "@/api/admin/types";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

// The re-read of a mailbox source's folder from a day (#3096): the Re-read
// folder action beside Edit, its dialog, and the card showing the latest
// re-read on the source's page while it runs and once it has finished.

/** MAX_DAYS is how far back a re-read may start. */
export const MAX_DAYS = 365;

/** dayInput is a date as a date input holds it, in local time. */
function dayInput(d: Date): string {
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

/** dayRange is the first and last day a re-read may start on, relative to now. */
export function dayRange(now: Date): { min: string; max: string } {
  const min = new Date(now);
  min.setDate(min.getDate() - MAX_DAYS);
  return { min: dayInput(min), max: dayInput(now) };
}

/** dayAllowed reports whether a day picked is one a re-read may start on. */
export function dayAllowed(day: string, now: Date): boolean {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(day)) return false;
  const { min, max } = dayRange(now);
  return day >= min && day <= max;
}

/** dayLabel shows a YYYY-MM-DD day as the page writes dates: Dec 1, 2026. */
export function dayLabel(day: string): string {
  const [y = 0, m = 1, d = 1] = day.split("-").map(Number);
  return new Date(y, m - 1, d).toLocaleDateString(undefined, { month: "short", day: "numeric", year: "numeric" });
}

/** timeLabel shows a time of day: 10:42. */
function timeLabel(iso: string): string {
  return new Date(iso).toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" });
}

/** RereadAction is the Re-read folder button and its dialog, for a mailbox source. */
export function RereadAction({ source, now = new Date() }: { source: WebhookSource; now?: Date }) {
  const [open, setOpen] = useState(false);
  if (source.config.input !== "imap" || !source.config.imap) return null;
  return (
    <>
      <Button type="button" variant="outline" size="xs" onClick={() => setOpen(true)}>
        <RotateCcw />
        Re-read folder
      </Button>
      {open && <RereadDialog source={source} now={now} onClose={() => setOpen(false)} />}
    </>
  );
}

function RereadDialog({ source, now, onClose }: { source: WebhookSource; now: Date; onClose: () => void }) {
  const folders = source.config.imap?.folders ?? [];
  const [folder, setFolder] = useState(folders[0] ?? "");
  const [since, setSince] = useState(() => {
    const week = new Date(now);
    week.setDate(week.getDate() - 7);
    return dayInput(week);
  });
  const reread = useRereadWebhookFolder(source.name);
  const range = dayRange(now);
  const ok = dayAllowed(since, now);
  return (
    <Dialog open onOpenChange={(o) => !o && !reread.isPending && onClose()}>
      <DialogContent className="max-w-md">
        <DialogHeader>
          <DialogTitle>Re-read a folder of {source.name}</DialogTitle>
          <DialogDescription>
            Reads the folder&apos;s messages since this day under the source&apos;s rules as they are now, and files the
            ones they allow. A message already filed is not filed again. New mail keeps arriving as usual.
          </DialogDescription>
        </DialogHeader>
        <div className="space-y-3">
          <div className="space-y-1">
            <Label htmlFor="reread-folder">Folder</Label>
            <select
              id="reread-folder"
              className="h-9 w-full rounded-md border bg-background px-2 text-sm"
              value={folder}
              onChange={(e) => setFolder(e.target.value)}
            >
              {folders.map((f) => (
                <option key={f} value={f}>
                  {f}
                </option>
              ))}
            </select>
          </div>
          <div className="space-y-1">
            <Label htmlFor="reread-since">From</Label>
            <Input
              id="reread-since"
              type="date"
              min={range.min}
              max={range.max}
              value={since}
              aria-invalid={!ok}
              onChange={(e) => setSince(e.target.value)}
            />
            <p className={ok ? "text-xs text-muted-foreground" : "text-xs text-destructive"}>
              {ok ? "Up to 365 days back, at most 10,000 messages a run." : "Choose a day within the last 365 days."}
            </p>
          </div>
          {reread.error && (
            <Alert variant="destructive" className="py-2">
              <AlertDescription>{reread.error.message}</AlertDescription>
            </Alert>
          )}
        </div>
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onClose} disabled={reread.isPending}>
            Cancel
          </Button>
          <Button
            type="button"
            disabled={!ok || !folder || reread.isPending}
            onClick={() => reread.mutate({ folder, since }, { onSuccess: onClose })}
          >
            Re-read
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/** COUNT_LABELS name each reason a re-read counted, in the order shown. */
export const COUNT_LABELS: { key: keyof WebhookRereadCounts; label: string }[] = [
  { key: "filed", label: "Filed" },
  { key: "already_filed", label: "Already filed" },
  { key: "not_allowed", label: "Held back: sender not allowed" },
  { key: "unauthenticated", label: "Held back: failed sender authentication" },
  { key: "unreadable", label: "Could not be read" },
];

/** RereadCard is the latest re-read on the source's page: running, finished or stopped. */
export function RereadCard({ reread }: { reread?: WebhookReread | null }) {
  if (!reread) return null;
  const from = dayLabel(reread.since);
  const n = reread.read.toLocaleString();
  if (reread.state === "waiting" || reread.state === "running") {
    return (
      <SectionCard title="Re-read">
        <div data-testid="reread-card">
          <p className="text-sm font-medium">
            Re-reading {reread.folder} from {from}
          </p>
          <p className="mt-1 text-sm text-muted-foreground">
            Started by {reread.started_by || "an administrator"} at {timeLabel(reread.started_at)} &middot; {n} messages
            read so far. You can leave this page; it keeps running.
          </p>
        </div>
      </SectionCard>
    );
  }
  const failed = reread.state === "failed";
  return (
    <SectionCard title="Re-read">
      <div data-testid="reread-card" className="space-y-3">
        {failed ? (
          <Alert variant="destructive" className="py-2">
            <AlertDescription>
              <span className="block font-medium">The re-read of {reread.folder} stopped</span>
              {reread.error} Nothing more was filed; {n} messages read before it stopped were filed as counted below.
            </AlertDescription>
          </Alert>
        ) : (
          <p className="text-sm font-medium">
            Re-read {reread.folder} from {from}
            {reread.finished_at ? ` · finished ${timeLabel(reread.finished_at)}` : ""}
          </p>
        )}
        <dl className="grid gap-3 text-xs sm:grid-cols-3">
          {COUNT_LABELS.map((c) => (
            <div key={c.key}>
              <dt className="text-muted-foreground">{c.label}</dt>
              <dd className="mt-0.5 text-sm tabular-nums">{reread.counts[c.key].toLocaleString()}</dd>
            </div>
          ))}
          <div>
            <dt className="text-muted-foreground">Read</dt>
            <dd className="mt-0.5 text-sm tabular-nums">{n}</dd>
          </div>
        </dl>
        {reread.limited && (
          <p className="text-xs text-muted-foreground">
            The folder held more than 10,000 messages from that day; the rest were not read. Re-read from a later day for
            them.
          </p>
        )}
      </div>
    </SectionCard>
  );
}
