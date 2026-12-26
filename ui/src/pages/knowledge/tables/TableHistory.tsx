import type { Change } from "@/api/portal/catalog";
import { useTableHistory } from "@/api/portal/hooks/catalogTables";
import { useNames } from "@/api/portal/hooks/names";
import { HistoryPart } from "../parts/HistoryPart";
import { Difference, OneChange } from "../parts/OneChange";
import type { CatalogWriting } from "../parts/useCatalogWriting";
import { partWord, sayChange, sayPart } from "./words";

/** What was written about a table or a column, and putting an old text back. */
export function TableHistory({ reference, title, nameOf, writing, writable }: { reference: string; title?: string; nameOf: (value: string) => string; writing: CatalogWriting; writable: boolean }) {
  const { data: changes, isError, refetch } = useTableHistory(reference);
  const names = useNames((changes ?? []).map((c) => c.written_by));
  const who = (email: string) => names[email.toLowerCase()] ?? email;
  const isLater = (change: Change) => changes!.findIndex((c) => c.aspect === change.aspect) < changes!.indexOf(change);
  const back = (change: Change) => writing.restore(reference, change.id, `${partWord(change.aspect)}: ${isLater(change) ? "an older one is back. The newer ones stay in the history" : "as it was before"}`);
  return (
    <HistoryPart title={title} changes={changes} failed={isError && !changes} onAgain={() => void refetch()} none="No description or notes yet.">
      {(change) => (
        <OneChange key={change.id} title={sayChange(change)} by={who(change.written_by)} at={change.written_at} onPutBack={writable ? () => back(change) : undefined} putBackLabel={change.previous === undefined || change.previous === null ? "Take it out again" : undefined}>
          <Difference before={sayPart(change.aspect, change.previous, nameOf)} after={sayPart(change.aspect, change.value, nameOf)} />
        </OneChange>
      )}
    </HistoryPart>
  );
}
