import { useState } from "react";

import { useCompared, useRemoveFound, type Outcome } from "@/api/tables/reconcile";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { plural, sayCount } from "@/lib/values";
import { itemsOf, type Item } from "./items";

/** The most that the server removes at once. */
const MOST = 500;
const NAMED = 6;

/** Choosing leftover tables and entries, removing them, and what came of it. */
export function useRemoving(connection: string) {
  const { data } = useCompared(connection);
  const remove = useRemoveFound(connection);
  const [ticked, setTicked] = useState<ReadonlySet<string>>(new Set());
  const [asking, setAsking] = useState(false);
  const [outcomes, setOutcomes] = useState<Outcome[] | null>(null);
  const items = data ? itemsOf(data).filter((i) => ticked.has(i.id)) : [];
  const choose = (ids: string[], on: boolean) => setTicked((was) => new Set(on ? [...was, ...ids] : [...was].filter((id) => !ids.includes(id))));
  const run = async () => {
    setOutcomes(null);
    const done = await remove.mutateAsync(items.map((i) => i.removal)).catch((e: Error) => { throw new Error(`Nothing was removed. ${e.message}`); });
    setAsking(false);
    setOutcomes(done);
    setTicked(new Set());
  };
  return {
    chosen: new Set(items.map((i) => i.id)) as ReadonlySet<string>,
    choose,
    forget: () => setOutcomes(null),
    result: outcomes && <Result outcomes={outcomes} />,
    bar: items.length > 0 && <Bar count={items.length} onRemove={() => setAsking(true)} onClear={() => setTicked(new Set())} />,
    question: asking && <Question items={items} onClose={() => setAsking(false)} onYes={run} />,
  };
}

export type Removing = ReturnType<typeof useRemoving>;

function Bar({ count, onRemove, onClear }: { count: number; onRemove: () => void; onClear: () => void }) {
  return (
    <div role="region" aria-label="Selected" className="sticky bottom-0 z-10 flex flex-wrap items-center gap-2 rounded-lg border bg-card px-4 py-2.5 shadow-lg">
      <span role="status" className="min-w-0 flex-1 basis-24 font-semibold">{sayCount(count)} selected</span>
      <Button type="button" variant="destructive" reason={count > MOST && `Up to ${sayCount(MOST)} can be removed at once.`} onClick={onRemove}>Remove {sayCount(count)}…</Button>
      <Button type="button" variant="ghost" onClick={onClear}>Clear</Button>
    </div>
  );
}

function Names({ items }: { items: Item[] }) {
  return (
    <ul className="list-disc pl-5">
      {items.slice(0, NAMED).map((i) => <li key={i.id} className="font-mono text-code wrap-anywhere">{i.name}</li>)}
      {items.length > NAMED && <li>and {sayCount(items.length - NAMED)} more</li>}
    </ul>
  );
}

function Question({ items, onClose, onYes }: { items: Item[]; onClose: () => void; onYes: () => Promise<void> }) {
  const tables = items.filter((i) => i.removal.action === "drop");
  const entries = items.filter((i) => i.removal.action === "forget");
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title={`Remove ${plural(items.length, "item")}?`}
      description={
        <div className="grid gap-2">
          {tables.length > 0 && <div><p>{plural(tables.length, "table")} {tables.length === 1 ? "is" : "are"} deleted:</p><Names items={tables} /></div>}
          {entries.length > 0 && <div><p>{plural(entries.length, "entry", "entries")} {entries.length === 1 ? "is" : "are"} removed from the list:</p><Names items={entries} /></div>}
          <p>The files stay. This cannot be undone.</p>
        </div>
      }
      confirmLabel={`Remove ${sayCount(items.length)}`}
      destructive
      onConfirm={onYes}
    />
  );
}

/** What was removed and what was not, with the reasons. It stays until the next time. */
function Result({ outcomes }: { outcomes: Outcome[] }) {
  const not = outcomes.filter((o) => !o.done);
  const done = outcomes.length - not.length;
  return (
    <div role="status">
      <Note tone={not.length > 0 ? "warn" : "plain"} title={done > 0 ? `${sayCount(done)} removed.` : "Nothing was removed."}>
        {not.length > 0 && (
          <>
            {sayCount(not.length)} {not.length === 1 ? "was" : "were"} not:
            <ul className="list-disc pl-5">{not.map((o, i) => <li key={i}><span className="font-mono text-code">{o.table}</span>: {o.reason}</li>)}</ul>
          </>
        )}
      </Note>
    </div>
  );
}
