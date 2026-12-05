import { useMemo, useState } from "react";
import { RefreshCw } from "lucide-react";
import { useWaiting, type WaitingEntry, type WaitingKind, type WaitingResult } from "@/api/portal/hooks/waiting";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { compareOrdinal } from "@/lib/sortByName";
import { WaitingRow, type Settled } from "./waitingRows";
import { countText, threadOfLink, unavailableText } from "./waitingText";

// WaitingPanel is the Inbox's Waiting on you tab (#2907): everything that
// needs the reader, from every source, newest first, each acted on where it
// is listed. The rail badge and Home read the same list and count.

const keyOf = (e: WaitingEntry) => `${e.kind}:${e.id}`;

/** merged keeps a row the reader acted on in place after the refresh drops it. */
export function merged(data: WaitingEntry[], settled: Record<string, { entry: WaitingEntry }>): WaitingEntry[] {
  const listed = new Set(data.map(keyOf));
  const gone = Object.values(settled)
    .map((s) => s.entry)
    .filter((e) => !listed.has(keyOf(e)));
  if (gone.length === 0) return data;
  return [...data, ...gone].sort(
    (a, b) => compareOrdinal(b.since, a.since) || compareOrdinal(a.kind, b.kind) || compareOrdinal(a.id, b.id),
  );
}

export function WaitingPanel({
  onOpenThread,
  onNavigate,
}: {
  onOpenThread: (id: string) => void;
  onNavigate: (path: string) => void;
}) {
  const waiting = useWaiting();
  if (waiting.isLoading) return <Loading />;
  if (waiting.error) return <LoadFailed onRetry={() => void waiting.refetch()} />;
  return (
    <div>
      <Unavailable kinds={waiting.data?.unavailable ?? []} onRetry={() => void waiting.refetch()} />
      <Entries result={waiting.data} onOpenThread={onOpenThread} onNavigate={onNavigate} />
    </div>
  );
}

function Loading() {
  return (
    <div className="space-y-3 p-4" aria-busy="true" aria-label="Loading what is waiting on you">
      {[0, 1, 2].map((i) => (
        <div key={i} className="space-y-2">
          <Skeleton className="h-3 w-32" />
          <Skeleton className="h-4 w-2/3" />
          <Skeleton className="h-3 w-1/2" />
        </div>
      ))}
    </div>
  );
}

function LoadFailed({ onRetry }: { onRetry: () => void }) {
  return (
    <div className="flex flex-wrap items-center gap-3 p-4">
      <p className="text-sm">What is waiting on you could not be loaded.</p>
      <Button size="sm" variant="outline" onClick={onRetry}>
        <RefreshCw /> Try again
      </Button>
    </div>
  );
}

/** Unavailable names the kinds that could not be read, so the rest reads as current. */
function Unavailable({ kinds, onRetry }: { kinds: WaitingKind[]; onRetry: () => void }) {
  if (kinds.length === 0) return null;
  return (
    <Alert className="rounded-none border-x-0 border-t-0">
      <AlertDescription className="flex flex-wrap items-center justify-between gap-2">
        <span>{unavailableText(kinds)}</span>
        <Button size="xs" variant="outline" onClick={onRetry}>
          Try again
        </Button>
      </AlertDescription>
    </Alert>
  );
}

function Entries({
  result,
  onOpenThread,
  onNavigate,
}: {
  result: WaitingResult | undefined;
  onOpenThread: (id: string) => void;
  onNavigate: (path: string) => void;
}) {
  const [settled, setSettled] = useState<Record<string, { entry: WaitingEntry; note: Settled }>>({});
  const listed = result?.data;
  const entries = useMemo(() => merged(listed ?? [], settled), [listed, settled]);
  const total = result?.total ?? 0;

  // A link that opens a thread opens it beside the list rather than leaving.
  const navigate = (path: string) => {
    const thread = threadOfLink(`/portal${path}`);
    if (thread) onOpenThread(thread);
    else onNavigate(path);
  };

  if (entries.length === 0) {
    return (
      <div className="space-y-1 px-4 py-8 text-center">
        <p className="font-medium">Nothing is waiting on you</p>
        <p className="text-sm text-muted-foreground">
          Requests you can decide, feedback on what you own, mentions and validations appear here when they need you.
        </p>
      </div>
    );
  }
  return (
    <>
      {total > 0 && <p className="border-b px-4 py-2 text-xs text-muted-foreground">{countText(total)}</p>}
      <ul aria-label="Waiting on you">
        {entries.map((e) => {
          const key = keyOf(e);
          return (
            <WaitingRow
              key={key}
              entry={e}
              settled={settled[key]?.note}
              onSettle={(note) => setSettled((cur) => ({ ...cur, [key]: { entry: e, note } }))}
              onDismiss={() =>
                setSettled((cur) => {
                  const { [key]: _gone, ...rest } = cur;
                  return rest;
                })
              }
              onOpenThread={onOpenThread}
              onNavigate={navigate}
            />
          );
        })}
      </ul>
      <More total={total} shown={listed?.length ?? 0} />
    </>
  );
}

/** More says the list shows the newest only, when there are more than it holds. */
function More({ total, shown }: { total: number; shown: number }) {
  if (total <= shown) return null;
  return (
    <p className="border-t px-4 py-2 text-xs text-muted-foreground">
      Showing the newest {shown}. Act on these and the rest appear.
    </p>
  );
}
