import { useChangeset } from "@/api/portal/hooks";
import type { Changeset, ChangesetTarget } from "@/api/admin/types";
import { Badge } from "@/components/ui/badge";
import { JsonBlock, LabeledBlock } from "./fields";
import { formatCategory } from "./helpers";

// OPEN_TARGETS is how many targets a changeset may hold and still open each.
const OPEN_TARGETS = 3;

// targetNames are the places a changeset wrote, whether one or several (#3573).
export function targetNames(changeset: Changeset): string[] {
  if (changeset.targets.length === 0) return [changeset.target_urn];
  return changeset.targets.map((t) => t.target_urn);
}

// TargetsCell is a changeset's targets in one table cell: the first, and how
// many more it wrote.
export function TargetsCell({ changeset }: { changeset: Changeset }) {
  const [first, ...more] = targetNames(changeset);
  return (
    <>
      <div className="truncate" title={first}>
        {first}
      </div>
      {more.length > 0 && (
        <div className="font-sans text-muted-foreground" title={more.join("\n")}>
          and {more.length} more
        </div>
      )}
    </>
  );
}

// ChangesetValues is what a changeset replaced and what it wrote, for the one
// place it changed or for each of several.
export function ChangesetValues({ changeset }: { changeset: Changeset }) {
  if (changeset.targets.length > 0) return <SeveralTargets targets={changeset.targets} />;
  return (
    <>
      <LabeledBlock label="Previous Value">
        <JsonBlock value={changeset.previous_value} />
      </LabeledBlock>

      <LabeledBlock label="New Value">
        <JsonBlock value={changeset.new_value} />
      </LabeledBlock>
    </>
  );
}

// rollbackDescription is what rolling a changeset back does.
export function rollbackDescription(changeset: Changeset): string {
  const count = changeset.targets.length;
  if (count === 0) return "The values it wrote are restored to what they were before it was applied.";
  return `All ${count} targets are restored to what they held before it was applied. If one was changed since, none is restored.`;
}

// SeveralTargets is each target of a changeset, with what it held before and
// after.
function SeveralTargets({ targets }: { targets: ChangesetTarget[] }) {
  return (
    <LabeledBlock label={`Targets (${targets.length})`}>
      <ul className="space-y-2">
        {targets.map((t) => (
          <li key={t.target_urn}>
            <details className="min-w-0 rounded border" open={targets.length <= OPEN_TARGETS}>
              <summary className="cursor-pointer p-2 text-xs">
                <span className="break-all font-mono">{t.target_urn}</span>{" "}
                <Badge variant="muted">{formatCategory(t.change_type)}</Badge>
              </summary>
              <div className="space-y-3 border-t p-2">
                <LabeledBlock label="Previous Value">
                  <JsonBlock value={t.previous_value} />
                </LabeledBlock>
                <LabeledBlock label="New Value">
                  <JsonBlock value={t.new_value} />
                </LabeledBlock>
              </div>
            </details>
          </li>
        ))}
      </ul>
    </LabeledBlock>
  );
}

// AppliedTo names every place the changeset an insight was applied in wrote.
// It is absent while that is unknown, and for a reader who may not read
// changesets.
export function AppliedTo({ changesetId }: { changesetId: string }) {
  const { data } = useChangeset(changesetId);
  if (!data) return null;
  return (
    <LabeledBlock label="Applied To">
      <ul className="space-y-1">
        {targetNames(data).map((name) => (
          <li key={name} className="break-all font-mono text-xs">
            {name}
          </li>
        ))}
      </ul>
    </LabeledBlock>
  );
}
