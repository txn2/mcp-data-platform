import { useLastEvent } from "@/api/automations/sources";
import { JsonBlock } from "@/components/ui/json";
import { NotLoaded } from "@/components/ui/say";
import { Skeleton } from "@/components/ui/skeleton";
import { sayWhen } from "@/lib/values";

/** The newest event of a source, as the code gets it. Whoever sent it wrote it, so it is text. */
export function LastEvent({ automation, source, form }: { automation: string; source: string; form: boolean }) {
  const { data, isError, refetch } = useLastEvent(automation, source);
  if (isError) return <NotLoaded small what="The last event" onRetry={() => void refetch()} />;
  if (data === undefined) return <Skeleton className="h-24 w-full" />;
  if (data === null) return <p className="text-xs text-muted-foreground">{form ? "Nobody has sent the form yet" : "No event has arrived yet"}, so there is no example.</p>;
  const { event, encrypted, too_large: large } = data;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-1.5">
      <JsonBlock title={`The last event${event.received_at ? `, ${sayWhen(new Date(event.received_at))}` : ""}`} value={event} />
      {large && <p className="text-xs text-muted-foreground">Its contents are too large to show here.</p>}
      {Boolean(encrypted?.length) && <p className="text-xs text-muted-foreground">Encrypted answers are left out: {encrypted!.join(", ")}.</p>}
      <p className="text-xs text-muted-foreground">The code reads it as <code className="font-mono text-code">run.event</code>.</p>
    </div>
  );
}
