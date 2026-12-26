import { useStopReread } from "@/api/admin/hooks/webhookSource";
import type { WebhookReread } from "@/api/admin/types";
import { Button } from "@/components/ui/button";
import { ProgressBar } from "@/components/ui/job";
import { Note } from "@/components/ui/say";
import { toast } from "@/lib/toast";
import { plural, sayCount, sayDate, sayWhen } from "@/lib/values";
import { Known, Part } from "./parts";
import type { FactOf } from "./senderFacts";

/** "December 17": a day as the server writes it, 2026-12-17. */
export const sayDay = (day: string): string => sayDate(new Date(`${day}T12:00:00`));

const countsOf = ({ counts: c }: WebhookReread): FactOf[] => [
  ["New", sayCount(c.filed)],
  ["Already stored", sayCount(c.already_filed)],
  ["Sender not allowed", sayCount(c.not_allowed)],
  ["Possibly forged", sayCount(c.unauthenticated)],
  ["Could not be read", sayCount(c.unreadable)],
];

const From = ({ reread: r }: { reread: WebhookReread }) => <><b className="wrap-anywhere">{r.folder}</b> from {sayDay(r.since)} on</>;

function Running({ source, reread: r }: { source: string; reread: WebhookReread }) {
  const stop = useStopReread(source);
  return (
    <>
      <p role="status"><From reread={r} />. {r.state === "waiting" ? "The import starts in a moment." : `${plural(r.read, "message")} read${r.total ? ` of about ${sayCount(r.total)}` : ""}. You can leave this page.`}</p>
      {r.state === "running" && <ProgressBar share={r.total ? Math.min(100, (r.read / r.total) * 100) : null} label="Import progress" />}
      <div><Button type="button" variant="outline" busy={stop.isPending && "Stopping…"} onClick={() => stop.mutate(undefined, { onError: (e) => toast({ text: `The import could not be stopped: ${e.message}` }) })}>Stop</Button></div>
    </>
  );
}

const ended = ({ state, finished_at: at }: WebhookReread) => `${state === "stopped" ? "Stopped" : "Completed"}${at ? ` ${sayWhen(new Date(at))}` : ""}.`;

function Limited({ reread: r }: { reread: WebhookReread }) {
  if (!r.limited) return null;
  return <Note tone="warn" title={`There were more than ${sayCount(r.read)} messages.`}>The remaining messages were not imported.{r.continue_from && ` To continue, import the folder again from ${sayDay(r.continue_from)}.`}</Note>;
}

/** The latest time a folder was read again: how far it is, or what came of it. */
export function RereadCard({ source, reread: r, reason, onAgain }: { source: string; reread: WebhookReread; reason?: string; onAgain: () => void }) {
  if (r.state === "waiting" || r.state === "running") return <Part title="Importing from a folder"><Running source={source} reread={r} /></Part>;
  const failed = r.state === "failed";
  return (
    <Part title="Importing from a folder">
      {failed && <Note tone="error" title="The import stopped before it was complete.">{r.error && <span className="block">{r.error}</span>}Messages that were already imported are kept.</Note>}
      <p><From reread={r} />. {plural(r.read, "message")} read. {!failed && ended(r)}</p>
      <Limited reread={r} />
      <Known facts={countsOf(r)} />
      {failed && <div><Button type="button" variant="outline" reason={reason} onClick={onAgain}>Import again</Button></div>}
    </Part>
  );
}
