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
  ["Stored now", sayCount(c.filed)],
  ["Stored before", sayCount(c.already_filed)],
  ["Sender not allowed", sayCount(c.not_allowed)],
  ["Perhaps forged", sayCount(c.unauthenticated)],
  ["Could not be read", sayCount(c.unreadable)],
];

const From = ({ reread: r }: { reread: WebhookReread }) => <><b className="wrap-anywhere">{r.folder}</b> from {sayDay(r.since)} on</>;

function Running({ source, reread: r }: { source: string; reread: WebhookReread }) {
  const stop = useStopReread(source);
  return (
    <>
      <p role="status"><From reread={r} />. {r.state === "waiting" ? "It starts in a moment." : `${plural(r.read, "message")} read${r.total ? ` of about ${sayCount(r.total)}` : ""}. You can leave this page.`}</p>
      {r.state === "running" && <ProgressBar share={r.total ? Math.min(100, (r.read / r.total) * 100) : null} label="Messages read" />}
      <div><Button type="button" variant="outline" busy={stop.isPending && "Stopping…"} onClick={() => stop.mutate(undefined, { onError: (e) => toast({ text: `It was not stopped: ${e.message}` }) })}>Stop</Button></div>
    </>
  );
}

const ended = ({ state, finished_at: at }: WebhookReread) => `${state === "stopped" ? "Stopped" : "Finished"}${at ? ` ${sayWhen(new Date(at))}` : ""}.`;

function Limited({ reread: r }: { reread: WebhookReread }) {
  if (!r.limited) return null;
  return <Note tone="warn" title={`There were more than ${sayCount(r.read)} messages.`}>The rest was not read.{r.continue_from && ` Read the folder again from ${sayDay(r.continue_from)} on.`}</Note>;
}

/** The latest time a folder was read again: how far it is, or what came of it. */
export function RereadCard({ source, reread: r, reason, onAgain }: { source: string; reread: WebhookReread; reason?: string; onAgain: () => void }) {
  if (r.state === "waiting" || r.state === "running") return <Part title="Reading a folder again"><Running source={source} reread={r} /></Part>;
  const failed = r.state === "failed";
  return (
    <Part title="Reading a folder again">
      {failed && <Note tone="error" title="It stopped before the end.">{r.error && <span className="block">{r.error}</span>}What was stored until then stays.</Note>}
      <p><From reread={r} />. {plural(r.read, "message")} read. {!failed && ended(r)}</p>
      <Limited reread={r} />
      <Known facts={countsOf(r)} />
      {failed && <div><Button type="button" variant="outline" reason={reason} onClick={onAgain}>Read it again</Button></div>}
    </Part>
  );
}
