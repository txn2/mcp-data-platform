import type { DefinitionChange, OneDefinition } from "@/api/portal/hooks/definitions";
import { useDefinitionHistory } from "@/api/portal/hooks/definitions";
import { useNames } from "@/api/portal/hooks/names";
import { plural } from "@/lib/values";
import { lastName } from "../parts/catalogPlaces";
import { HistoryPart } from "../parts/HistoryPart";
import { Difference, OneChange } from "../parts/OneChange";
import type { DefinitionWriting } from "./useDefinitionWriting";
import { isCreated, linesOf, quoted, sayChange, WORDS } from "./words";

/** Why the numbers of a merge do not add up to all places that the other tag had. */
function sayMerged({ name, changed, same, back }: NonNullable<DefinitionChange["merged"]>) {
  if (back) return `${quoted(name)} is a separate tag again.`;
  const had = same > 0 ? ` ${plural(same, "place")} already had both tags.` : "";
  return `${changed ? `${plural(changed, "place")} with ${quoted(name)} now ${changed === 1 ? "has" : "have"} this tag.` : "No tables or columns were changed."}${had}`;
}

function What({ change, nameOf }: { change: DefinitionChange; nameOf: (value: string) => string }) {
  if (change.what === "merged") return <p>{sayMerged(change.merged!)}</p>;
  if (change.what === "uses") {
    return (
      <>
        <Difference before={linesOf(change.removed)} after={linesOf(change.added)} said={false} />
        {change.hidden ? <p className="text-muted-foreground">And {plural(change.hidden, "table")} you do not have access to.</p> : null}
      </>
    );
  }
  const say = (value: string | undefined) => (change.what === "parent" ? (value ? nameOf(value) : "No group") : (value ?? ""));
  return <Difference before={say(change.previous)} after={say(change.value)} />;
}

function usesLabel({ added = [], removed = [] }: DefinitionChange) {
  if (added.length && removed.length) return "Undo this change";
  const it = added.length + removed.length === 1 ? "it" : "them";
  return added.length ? `Remove ${it}` : `Restore ${it}`;
}

function labelOf(change: DefinitionChange) {
  if (change.what === "merged") return `Restore ${quoted(change.merged!.name)}`;
  return change.what === "uses" ? usesLabel(change) : "Restore previous version";
}

/** The first name has nothing before it, and a merge that was taken back is over. */
function canGoBack(change: DefinitionChange, later: DefinitionChange[]): boolean {
  const { what, id, merged, added = [], removed = [] } = change;
  if (what === "uses") return added.length + removed.length > 0;
  if (!id) return false;
  if (merged) return !merged.back && !later.some((c) => c.merged?.back && c.merged.name === merged.name);
  return !isCreated(change);
}

/** What changed about it: its name, its meaning, its group, and where it is used. */
export function DefinitionHistory({ definition, writing }: { definition: OneDefinition; writing: DefinitionWriting }) {
  const { data, isError, refetch } = useDefinitionHistory(definition.reference);
  const changes = data ? (data.changes ?? []) : undefined;
  const people = useNames((changes ?? []).map((c) => c.written_by));
  const nameOf = (reference: string) => data?.names[reference] ?? lastName(reference);
  const { tables } = WORDS[definition.kind];
  return (
    <HistoryPart changes={changes} failed={isError && !data} onAgain={() => void refetch()} none="No changes yet.">
      {(change) => {
        const at = changes!.indexOf(change);
        return (
          <OneChange
            key={change.id ?? `${change.written_at} ${at}`}
            title={sayChange(change, tables)}
            by={people[change.written_by.toLowerCase()] ?? change.written_by}
            at={change.written_at}
            onPutBack={definition.writable && canGoBack(change, changes!.slice(0, at)) ? () => writing.restore(definition, change) : undefined}
            putBackLabel={labelOf(change)}
          >
            {isCreated(change) ? undefined : <What change={change} nameOf={nameOf} />}
          </OneChange>
        );
      }}
    </HistoryPart>
  );
}
