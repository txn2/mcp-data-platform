import { useState, type ReactNode } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { againTables, removeTable, updateTable, useScratchDetail, type ScratchDetail, type ScratchRow } from "@/api/tables/scratch";
import { CSV_NEEDS_REPAIR } from "@/api/tables/types";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { NotLoaded } from "@/components/ui/say";
import { hasOwnBox } from "@/lib/question";
import { toast } from "@/lib/toast";
import { plural, sayCount } from "@/lib/values";
import { sayHidden } from "./words";

type Row = ScratchRow & { base_version?: string };
type Asked = { what: "correct"; row: Row; reason: string } | { what: "remove"; row: Row } | null;

const typeOfProblem = (error: Error) => ("body" in error ? (error.body as { type?: string } | undefined)?.type : undefined);
const named = (row: ScratchRow) => `“${row.name}”`;

/** What the table did after it was told to update. */
export function sayUpdated(before: ScratchRow, after: ScratchRow): string {
  if (after.state === "making") return "The table is being recreated";
  if (after.state === "updating") return `${named(after)} is being ${before.version === after.newest_version ? "recreated" : "updated"}`;
  if (after.version !== before.version) return `${named(after)} now shows version ${sayCount(after.version)}`;
  return "The table is recreated from the file";
}

/** Updating, correcting and removing a table, the same from the list and from its page. */
export function useKeeping({ onRemoved }: { onRemoved?: () => void } = {}) {
  const qc = useQueryClient();
  const [busy, setBusy] = useState<string | null>(null);
  const [asked, setAsked] = useState<Asked>(null);
  const ask = (row: Row, reason = row.reason ?? "") => setAsked({ what: "correct", row, reason });

  const update = async (row: Row) => {
    if (busy) return;
    setBusy(row.id);
    try {
      toast({ text: sayUpdated(row, await updateTable(row.id, false, row.base_version)) });
    } catch (e) {
      const error = e as Error;
      // The file has to be corrected first, and nobody knew until now.
      if (typeOfProblem(error) === CSV_NEEDS_REPAIR) ask(row, error.message);
      else toast({ text: `The table could not be updated. ${error.message}` });
    } finally {
      setBusy(null);
      againTables(qc, row);
    }
  };
  const correct = async (row: Row) => {
    const after = await updateTable(row.id, true, row.base_version).catch((e: Error) => { throw new Error(`The file could not be corrected. ${e.message}`); }).finally(() => againTables(qc, row, true));
    setAsked(null);
    toast({ text: sayUpdated(row, after) });
  };
  const remove = async (row: Row) => {
    const { left } = await removeTable(row.id, row.base_version).catch((e: Error) => { throw new Error(`The table could not be removed. ${e.message}`); });
    setAsked(null);
    toast({ text: left ? `${named(row)} was removed from the list, but could not be deleted from the database. An administrator can remove it under Reconcile.` : `${named(row)} was removed` });
    onRemoved?.();
    againTables(qc, row);
  };

  const close = () => setAsked(null);
  return {
    busy,
    update: (row: Row) => void update(row),
    correct: (row: Row) => ask(row),
    remove: (row: Row) => setAsked({ what: "remove", row }),
    question: (
      <>
        {asked?.what === "correct" && <CorrectQuestion row={asked.row} reason={asked.reason} onClose={close} onYes={() => correct(asked.row)} />}
        {asked?.what === "remove" && <RemoveQuestion row={asked.row} onClose={close} onYes={() => remove(asked.row)} />}
      </>
    ),
  };
}

export type Keeping = ReturnType<typeof useKeeping>;

function CorrectQuestion({ row, reason, onClose, onYes }: { row: ScratchRow; reason: string; onClose: () => void; onYes: () => Promise<void> }) {
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title="Fix the file and update the table?"
      description={
        <div className="grid gap-2">
          <p>{reason} Line breaks are replaced with spaces. The corrected file is saved as version {sayCount(row.newest_version + 1)}, and version {sayCount(row.newest_version)} stays in the version history.</p>
          {row.follows && <p>Later versions with the same problem are corrected automatically.</p>}
        </div>
      }
      confirmLabel="Fix and update"
      busyLabel="Correcting…"
      onConfirm={onYes}
    />
  );
}

function RemoveQuestion({ row, onClose, onYes }: { row: ScratchRow; onClose: () => void; onYes: () => Promise<void> }) {
  const { data, isPending, isError, refetch } = useScratchDetail(row.id);
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title={hasOwnBox(row.name) ? "Remove this table?" : `Remove the table “${row.name}”?`}
      name={row.name}
      description={
        <div className="grid gap-2">
          <p>{row.source.missing ? "The source file was already deleted." : "The file is kept."} {data && <Users used={data.used_by} />} Queries that use it will fail. This cannot be undone.</p>
          {isError && <NotLoaded small what="The list of items that use this table" onRetry={() => void refetch()} />}
        </div>
      }
      checking={isPending}
      confirmLabel="Remove table"
      busyLabel="Removing…"
      destructive
      onConfirm={onYes}
    />
  );
}

/** What stops working with the table. */
function Users({ used }: { used: ScratchDetail["used_by"] }): ReactNode {
  const [first] = used.data;
  const seen = first && (used.data.length === 1
    ? <b>The {first.kind} “{first.name}” uses this table and will stop working.</b>
    : <b>{sayKinds(used.data)} use this table and will stop working.</b>);
  return <>{seen ?? "No other items use it."}{used.hidden > 0 && ` ${sayHidden(used, first ? "more " : "")} you do not have access to ${used.hidden === 1 ? "uses" : "use"} it${first ? " too" : ""}.`}</>;
}

function sayKinds(users: ScratchDetail["used_by"]["data"]): string {
  const count = (kind: string) => users.filter((u) => u.kind === kind).length;
  return [["automation", count("automation")], ["prompt", count("prompt")]].filter(([, n]) => n).map(([kind, n]) => plural(n as number, kind as string)).join(" and ");
}
