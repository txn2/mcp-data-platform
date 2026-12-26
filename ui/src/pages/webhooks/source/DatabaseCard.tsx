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
  if (!source.enabled) return <>No, the source is turned off</>;
  if (listener?.replica && listener.listening_since) return <>Yes, since {sayDateAndHour(new Date(listener.listening_since))} (server {listener.replica})</>;
  return <Status tone="bad" word={`No${listener?.last_error_at ? `. Disconnected ${sayWhen(new Date(listener.last_error_at))}` : ""}`} />;
}

function sayWaiting({ waiting, waiting_error: error }: SourcePage): string {
  if (error) return `Unknown: ${error}`;
  if (!waiting || waiting.rows === 0) return "None";
  return `${waiting.more ? "More than " : ""}${sayCount(waiting.rows)}${waiting.oldest ? `. Oldest: ${since(waiting.oldest)}` : ""}`;
}

function fromOf(p: WebhookPostgres, source: SourcePage): FactOf[] {
  if (p.mode === "notify") return [["Channels", (p.channels ?? []).join(", ")], ["While disconnected", "Notifications are lost"]];
  return [
    ["Table", p.table ?? ""],
    ["Waiting rows", sayWaiting(source)],
    ["Checks the table", `Every ${sayQuantity(p.poll_seconds || LOOKS, DURATION).replace(/^1 /, "")}, and when the database sends a notification`],
  ];
}

const sayTaken = (l?: WebhookListener) => `${sayCount(l?.delivered ?? 0)} stored, ${sayCount(l?.rejected ?? 0)} rejected`;

/** A failure of the past. One that lasts is said on top of the page. */
function LastFailure({ listener }: { listener?: WebhookListener }) {
  if (!listener?.last_failure || listener.last_error) return null;
  const at = listener.last_error_at ? `, ${sayWhen(new Date(listener.last_error_at))}` : "";
  return <Folded show={`Show last error${at}`} hide="Hide last error" label="Last error">{`${listener.last_failure}\n\nIt has worked again since then.`}</Folded>;
}

/** The database that is read, whether the portal is connected, and what waits there. */
export function DatabaseCard({ source, detail, go }: { source: SourcePage; detail: WebhookSourceDetail; go: (path: string) => void }) {
  const { postgres: listener, source: { config: { postgres: p } } } = detail;
  if (!p) return null;
  const facts: FactOf[] = [
    ["Connection", p.connection],
    ["Connected", <Connected source={source} listener={listener} />],
    ...fromOf(p, source),
    ["Since it was created", sayTaken(listener)],
    ["Maximum event size", sayQuantity(p.max_payload_bytes || LARGEST, SIZE)],
  ];
  return (
    <Part title="Database" action={<Button type="button" variant="outline" onClick={() => go(`/admin/connections/appdb/${encodeURIComponent(p.connection)}`)}>Open connection</Button>}>
      <Known facts={facts} />
      <LastFailure listener={listener} />
      {p.mode === "outbox" && <Soft>The portal deletes each row after it is stored.</Soft>}
    </Part>
  );
}
