import * as React from "react";
import { ChevronDown, ChevronRight, CircleCheck, ExternalLink, EyeOff, History, Terminal } from "lucide-react";

import { useFailedAgain, type FailedChange, type IndexFailure, type IndexReason } from "@/api/admin/hooks/indexing";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { ChartFrame } from "@/components/ui/chart";
import { TextBox } from "@/components/ui/document-parts";
import { Status } from "@/components/ui/status";
import { formatCount } from "@/lib/chart";
import { whyNot } from "@/lib/discussion";
import { toast } from "@/lib/toast";
import { plural, sayWhen } from "@/lib/values";
import type { Filters } from "../address";
import { itemName, itemPath, sayNextTry } from "./items";

type Go = (path: string) => void;
interface Ways {
  onNavigate: Go;
  /** Shows the runs that match, further down. */
  onRuns: (filters: Filters) => void;
}

const FIRST = 5;

/** Tries again, and says what became of it. */
function useTryAgain() {
  const change = useFailedAgain();
  const run = async (body: FailedChange) => {
    try {
      const { done, skipped } = await change.mutateAsync(body);
      toast({ text: done > 0 ? `${plural(done, "item is", "items are")} being indexed again` : `The item could not be indexed again: ${skipped[0]?.reason ?? "it is no longer in the list."}` });
    } catch (e) {
      toast({ text: `The item could not be indexed again: ${whyNot(e)}` });
    }
  };
  return { run, running: change.isPending };
}

function TakeOff({ item, onClose }: { item: IndexFailure; onClose: () => void }) {
  const change = useFailedAgain();
  const [failed, setFailed] = React.useState("");
  const run = async () => {
    setFailed("");
    try {
      const { skipped } = await change.mutateAsync({ action: "remove", keys: [item.key] });
      onClose();
      toast({ text: skipped[0] ? `The item could not be removed: ${skipped[0].reason}` : "Removed from the list" });
    } catch (e) {
      setFailed(`The item could not be removed: ${whyNot(e)}`);
    }
  };
  return (
    <ConfirmDialog
      open onOpenChange={(open) => { if (!open) onClose(); }} title="Remove from the list?" confirmLabel="Remove from list" error={failed} onConfirm={run}
      description={
        <div className="grid gap-2">
          <p className="font-semibold wrap-anywhere">{itemName(item)}</p>
          <p>The item is not indexed. Search finds it only by exact words.</p>
          <p>The platform checks for missing items every few minutes. If this item still exists and fails again, it returns to the list.</p>
        </div>
      }
    />
  );
}

const NOW = { running: <Status word="Being indexed" tone="go" />, pending: <Status word="Waiting" tone="wait" /> };

const sayTries = ({ kind_name, tries, last_at, now, next_at }: IndexFailure) =>
  `${kind_name}. ${tries === 1 ? "1 attempt" : `${formatCount(tries)} attempts`}, last ${sayWhen(new Date(last_at))}. ${now ? "" : sayNextTry(next_at)}`.trim();

function Item({ item, onNavigate, onRuns }: Ways & { item: IndexFailure }) {
  const { run, running } = useTryAgain();
  const [said, setSaid] = React.useState(false);
  const [taking, setTaking] = React.useState(false);
  const name = itemName(item);
  const path = itemPath(item);
  return (
    <li className="grid gap-x-3 gap-y-2 border-t py-2.5 first:border-t-0 sm:grid-cols-[minmax(0,1fr)_auto]">
      <div className="min-w-0">
        <p className="line-clamp-2 font-medium wrap-anywhere">{name}</p>
        <p className="text-xs text-muted-foreground">{sayTries(item)}</p>
        {said && <TextBox label="Error message"><span className="font-mono text-code">{item.error || "No error message was recorded."}</span></TextBox>}
      </div>
      <div className="flex items-center gap-2 sm:self-start">
        {item.now ? NOW[item.now] : <Button type="button" variant="outline" busy={running && "Indexing…"} aria-label={`Try again: ${name}`} onClick={() => void run({ action: "retry", keys: [item.key] })}>Try again</Button>}
        <ActionMenu
          label={`More actions for ${name}`}
          groups={[[
            { id: "said", label: said ? "Hide error message" : "Error message", icon: Terminal, onSelect: () => setSaid(!said) },
            ...(path ? [{ id: "open", label: `Open the ${item.kind_name.charAt(0).toLowerCase()}${item.kind_name.slice(1)}`, icon: ExternalLink, onSelect: () => onNavigate(path) }] : []),
            { id: "runs", label: "View indexing runs", icon: History, onSelect: () => onRuns({ item: item.key }) },
          ], [{ id: "off", label: "Remove from list…", icon: EyeOff, onSelect: () => setTaking(true) }]]}
        />
      </div>
      {taking && <TakeOff item={item} onClose={() => setTaking(false)} />}
    </li>
  );
}

/** The newest items that failed for one reason, and where the rest are. */
function Newest({ reason: { value, count, newest }, ...ways }: Ways & { reason: IndexReason }) {
  const [more, setMore] = React.useState(false);
  const all = more || newest.length <= FIRST;
  return (
    <div className="grid gap-1.5 pb-2 md:pl-6">
      <ul>{newest.slice(0, all ? undefined : FIRST).map((f) => <Item key={f.key} item={f} {...ways} />)}</ul>
      {!all && <Button type="button" variant="link" className="justify-self-start px-0" onClick={() => setMore(true)}>Show {newest.length - FIRST} more</Button>}
      {all && count > newest.length && (
        <p className="text-muted-foreground">Showing {newest.length} of {formatCount(count)}. <Button type="button" variant="link" size="text" onClick={() => ways.onRuns({ st: "failed", why: value })}>View indexing runs</Button></p>
      )}
    </div>
  );
}

function Reason({ reason, start, ...ways }: Ways & { reason: IndexReason; start: boolean }) {
  const { run, running } = useTryAgain();
  const [open, setOpen] = React.useState(start);
  const { value, name, count, again } = reason;
  const Sign = open ? ChevronDown : ChevronRight;
  const left = count - again;
  return (
    <li className="border-t first:border-t-0">
      <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 py-1.5">
        <h4 className="min-w-0 flex-1 basis-60">
          <Button type="button" variant="ghost" className="h-auto min-h-control w-full justify-start px-1 text-left font-semibold whitespace-normal" aria-expanded={open} onClick={() => setOpen(!open)}><Sign aria-hidden />{name} <span className="font-normal text-muted-foreground">{formatCount(count)}</span></Button>
        </h4>
        {again > 0 && <Status word={left > 0 ? `Indexing ${formatCount(again)} items again` : "Indexing all items again"} tone="go" />}
        {left > 1 && <Button type="button" variant="outline" busy={running && "Indexing…"} aria-label={`Try all again: ${name}`} onClick={() => void run({ action: "retry", reason: value })}>Try all again</Button>}
      </div>
      {open && <Newest reason={reason} {...ways} />}
    </li>
  );
}

/** What search finds only by its words, grouped by why, and the ways to repair it. */
export function Failed({ failed, reasons, ...ways }: Ways & { failed: number; reasons: IndexReason[] }) {
  if (failed === 0) return <ChartFrame title="Not indexed" height={40}><p className="inline-flex items-center gap-1.5"><CircleCheck aria-hidden className="size-4 text-ok" />No failed items.</p></ChartFrame>;
  return (
    <ChartFrame title="Not indexed" sub={`${plural(failed, "item")} failed. Search finds ${failed === 1 ? "it" : "them"} only by exact words, not by meaning.`} height={160}>
      <ul>{reasons.map((r, i) => <Reason key={r.value} reason={r} start={i === 0} {...ways} />)}</ul>
    </ChartFrame>
  );
}
