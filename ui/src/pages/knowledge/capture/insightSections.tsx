import type { Insight } from "@/api/admin/types";
import { EntityChip } from "@/components/knowledge/EntityChip";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { formatUser } from "@/lib/formatUser";
import { AppliedTo } from "./ChangesetTargets";
import { LabeledBlock, MetaField, MetaGrid } from "./fields";
import { isReturnedToReview } from "./helpers";

// InsightTables shows what the capture proposed and what it was about: the
// suggested catalog actions, and the columns it named. Both are absent on most
// insights, so each renders only when it has rows.
export function InsightTables({ insight }: { insight: Insight }) {
  return (
    <>
      {insight.suggested_actions.length > 0 && (
        <LabeledBlock label="Suggested Actions">
          <div className="rounded border">
            <Table className="text-xs">
              <TableHeader>
                <TableRow className="bg-muted/50">
                  <TableHead className="h-8">Type</TableHead>
                  <TableHead className="h-8">Target</TableHead>
                  <TableHead className="h-8">Detail</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {insight.suggested_actions.map((a, i) => (
                  <TableRow key={i}>
                    <TableCell className="font-mono">{a.action_type}</TableCell>
                    <TableCell className="max-w-[120px] truncate font-mono">
                      {a.target}
                    </TableCell>
                    <TableCell className="whitespace-normal">{a.detail}</TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        </LabeledBlock>
      )}

      {insight.related_columns.length > 0 && (
        <LabeledBlock label="Related Columns">
          <div className="rounded border">
            <Table className="text-xs">
              <TableHeader>
                <TableRow className="bg-muted/50">
                  <TableHead className="h-8">URN</TableHead>
                  <TableHead className="h-8">Column</TableHead>
                  <TableHead className="h-8">Relevance</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {insight.related_columns.map((c, i) => (
                  <TableRow key={i}>
                    <TableCell className="max-w-[120px] truncate font-mono">
                      {c.urn}
                    </TableCell>
                    <TableCell className="font-mono">{c.column}</TableCell>
                    <TableCell className="whitespace-normal">{c.relevance}</TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        </LabeledBlock>
      )}
    </>
  );
}

// InsightLifecycle records what has happened to the insight since capture: who
// reviewed it, who applied it, and the changeset that write produced. Each block
// appears only once that step has happened. An insight that is pending again
// after a rollback keeps its application, so the reviewer deciding it next reads
// the destination and changeset that were already tried (#1257).
export function InsightLifecycle({
  insight,
  userLabels,
}: {
  insight: Insight;
  userLabels: Record<string, string>;
}) {
  const at = (iso: string | undefined) => (iso ? new Date(iso).toLocaleString() : "-");
  return (
    <>
      {insight.reviewed_by && insight.status !== "superseded" && (
        <MetaGrid className="border-t pt-3">
          <MetaField label="Reviewed By" title={insight.reviewed_by}>
            {formatUser(insight.reviewed_by, userLabels[insight.reviewed_by])}
          </MetaField>
          <MetaField label="Reviewed At">{at(insight.reviewed_at)}</MetaField>
        </MetaGrid>
      )}

      {isReturnedToReview(insight) && (
        <p className="border-t pt-3 text-xs text-muted-foreground">
          Applied once and returned to the queue when the changeset below was
          rolled back. Approving it applies it again; rejecting it discards it.
        </p>
      )}

      {insight.applied_by && (
        <MetaGrid className="border-t pt-3">
          <MetaField label="Applied By" title={insight.applied_by}>
            {formatUser(insight.applied_by, userLabels[insight.applied_by])}
          </MetaField>
          <MetaField label="Applied At">{at(insight.applied_at)}</MetaField>
          {insight.changeset_ref && (
            <MetaField label="Changeset Ref" mono>
              {insight.changeset_ref}
            </MetaField>
          )}
        </MetaGrid>
      )}
      {insight.applied_by && insight.changeset_ref && <AppliedTo changesetId={insight.changeset_ref} />}

      {insight.status === "superseded" && (
        <SupersededBlock insight={insight} userLabels={userLabels} at={at} />
      )}
    </>
  );
}

// SupersededBlock records the supersede (#3022): who retired the insight and
// when, what replaced it, the note they left and, for one that was applied,
// that its changeset still stands.
function SupersededBlock({
  insight,
  userLabels,
  at,
}: {
  insight: Insight;
  userLabels: Record<string, string>;
  at: (iso: string | undefined) => string;
}) {
  return (
    <div className="space-y-3 border-t pt-3">
      {insight.reviewed_by && (
        <MetaGrid>
          <MetaField label="Superseded By" title={insight.reviewed_by}>
            {formatUser(insight.reviewed_by, userLabels[insight.reviewed_by])}
          </MetaField>
          <MetaField label="Superseded At">{at(insight.reviewed_at)}</MetaField>
        </MetaGrid>
      )}
      {insight.superseded_by && (
        <LabeledBlock label="Replaced by">
          <ReplacementLabel reference={insight.superseded_by} />
        </LabeledBlock>
      )}
      {insight.review_notes && (
        <LabeledBlock label="Review Note">
          <p className="text-sm">{insight.review_notes}</p>
        </LabeledBlock>
      )}
      {insight.changeset_ref && (
        <p className="text-xs text-muted-foreground">
          Its changeset <span className="font-mono">{insight.changeset_ref}</span> is still
          applied. Rolling it back is done from Changesets.
        </p>
      )}
    </div>
  );
}

// ReplacementLabel shows a replacement reference: a knowledge page as its
// chip; another insight by its ID.
function ReplacementLabel({ reference }: { reference: string }) {
  const insight = /^mcp:insight:(.+)$/.exec(reference);
  if (insight) {
    return (
      <span className="text-sm">
        <span className="font-mono">{insight[1]}</span>{" "}
        <span className="text-muted-foreground">(insight)</span>
      </span>
    );
  }
  return (
    <span className="text-sm">
      <EntityChip urn={reference} /> <span className="text-muted-foreground">(knowledge page)</span>
    </span>
  );
}
