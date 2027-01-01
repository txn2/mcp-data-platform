import type { Move } from "@/api/applications/moves";
import { Note } from "@/components/ui/say";
import { ChangeList, migrationLines, moveLines } from "./Changes";

/** What a promotion changes, and what it leaves alone. */
export function PromotionChanges({ move }: { move: Move }) {
  const { environment: to, migrations, same, release, running } = move;
  const apply = migrations.apply ?? [];
  return (
    <>
      {same
        ? <p>{running === release ? `${to} runs release ${release} already. Promoting it again updates the sites of that release that were not updated.` : `Release ${release} has the same automations, sites and migrations. Only the release number changes.`}</p>
        : (
          <section aria-label="What changes" className="grid grid-cols-[minmax(0,1fr)] gap-1">
            <p><b>What changes in {to}</b></p>
            <ChangeList label={`What changes in ${to}`} lines={[...migrationLines(apply, `will be applied to ${migrations.schema}`), ...moveLines(move)]} />
          </section>
        )}
      {(migrations.shared_with?.length ?? 0) > 0 && apply.length > 0 && <Note tone="warn" title={`The migrations also change the tables of ${migrations.shared_with!.join(" and ")}.`}>{to} shares its tables with it.</Note>}
      {apply.length > 0 && <p>A migration changes the tables in use. Rolling back to an earlier release reverses it only where that is possible, and data in new columns is lost.</p>}
      <p className="text-muted-foreground">No data is copied. {to} keeps its variables and its data.</p>
    </>
  );
}
