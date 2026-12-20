import type { EventsNotRun as NotRun } from "@/api/portal/hooks/scriptHandlers";
import { CodeText, asSentence } from "@/components/patterns/CodeText";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { formatWhen } from "./runFormat";

const events = (n: number) => (n === 1 ? "1 event" : `${n} events`);

// EventsNotRunAlert is the events a webhook handler stored and started no run
// for (#3193): how many since its last run, the last one, and why. The next
// run the handler starts takes it away.
export function EventsNotRunAlert({ notRun }: { notRun: NotRun | undefined }) {
  if (!notRun) return null;
  return (
    <Alert variant="warning" data-testid="events-not-run">
      <AlertTitle>{events(notRun.count)} started no run</AlertTitle>
      <AlertDescription>
        <p>
          The last, <span className="font-mono break-all">{notRun.event_id}</span>, arrived{" "}
          {formatWhen(notRun.received_at)}. <CodeText text={asSentence(notRun.reason)} />
        </p>
      </AlertDescription>
    </Alert>
  );
}

/** EventsNotRunBadge counts them in a list of handlers. */
export function EventsNotRunBadge({ notRun }: { notRun: NotRun | undefined }) {
  if (!notRun) return null;
  return (
    <Badge variant="warning" data-testid="events-not-run-badge">
      {events(notRun.count)} not run
    </Badge>
  );
}
