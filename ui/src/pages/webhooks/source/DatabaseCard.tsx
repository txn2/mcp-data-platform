import type { SourcePage } from "@/api/admin/hooks/webhookList";
import type { WebhookListener, WebhookPostgres, WebhookSourceDetail } from "@/api/admin/types";
import { Button } from "@/components/ui/button";
import { Status } from "@/components/ui/status";
import { DURATION, SIZE, sayQuantity } from "@/lib/quantity";
import { sayCount, sayDateAndHour, sayWhen } from "@/lib/values";
import { since } from "../words";
import { Folded, Known, Part, Soft } from "./parts";
import type { FactOf } from "./senderFacts";

const LARGEST = 65_536;
const LOOKS = 30;

function Connected({ source, listener }: { source: SourcePage; listener?: WebhookListener }) {
  if (!source.enabled) return <>No, it is turned off</>;
  if (listener?.replica && listener.listening_since) return <>Yes, since {sayDateAndHour(new Date(listener.listening_since))}. The server {listener.replica} listens</>;
  return <Status tone="bad" word={`No${listener?.last_error_at ? `. It was lost ${sayWhen(new Date(listener.last_error_at))}` : ""}`} />;
}

function sayWaiting({ waiting, waiting_error: error }: SourcePage): string {
  if (error) return `Not known: ${error}`;
  if (!waiting || waiting.rows === 0) return "None";
  return `${waiting.more ? "More than " : ""}${sayCount(waiting.rows)}${waiting.oldest ? `. The oldest waits for ${since(waiting.oldest)}` : ""}`;
}

function fromOf(p: WebhookPostgres, source: SourcePage): FactOf[] {
  if (p.mode === "notify") return [["Channels", (p.channels ?? []).join(", ")], ["When it is not connected", "What is sent then is lost"]];
  return [
    ["Table", p.table ?? ""],
    ["Rows that wait", sayWaiting(source)],
    ["Looks into the table", `Every ${sayQuantity(p.poll_seconds || LOOKS, DURATION).replace(/^1 /, "")}, and when the database tells it`],
  ];
}

const sayTaken = (l?: WebhookListener) => `${sayCount(l?.delivered ?? 0)} stored, ${sayCount(l?.rejected ?? 0)} refused`;

/** A failure of the past. One that lasts is said on top of the page. */
function LastFailure({ listener }: { listener?: WebhookListener }) {
  if (!listener?.last_failure || listener.last_error) return null;
  const at = listener.last_error_at ? `, ${sayWhen(new Date(listener.last_error_at))}` : "";
  return <Folded show={`Show the last failure${at}`} hide="Hide the last failure" label="The last failure">{`${listener.last_failure}\n\nIt has worked again since then.`}</Folded>;
}

/** The database that is read, whether the portal is connected, and what waits there. */
export function DatabaseCard({ source, detail, go }: { source: SourcePage; detail: WebhookSourceDetail; go: (path: string) => void }) {
  const { postgres: listener, source: { config: { postgres: p } } } = detail;
  if (!p) return null;
  const facts: FactOf[] = [
    ["Connection", p.connection],
    ["Connected", <Connected source={source} listener={listener} />],
    ...fromOf(p, source),
    ["Since it was made", sayTaken(listener)],
    ["Largest event", sayQuantity(p.max_payload_bytes || LARGEST, SIZE)],
  ];
  return (
    <Part title="Database" action={<Button type="button" variant="outline" onClick={() => go(`/admin/connections/appdb/${encodeURIComponent(p.connection)}`)}>Open the connection</Button>}>
      <Known facts={facts} />
      <LastFailure listener={listener} />
      {p.mode === "outbox" && <Soft>The portal deletes each row after it has taken it.</Soft>}
    </Part>
  );
}
