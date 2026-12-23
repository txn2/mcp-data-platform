import { useState, useCallback, useId } from "react";
import { useUpdateInsightStatus } from "@/api/admin/hooks";
import type { Insight } from "@/api/admin/types";
import { KnowledgeStatusBadge } from "@/components/knowledge/KnowledgeStatusBadge";
import { StatusBadge } from "@/components/cards/StatusBadge";
import { DrawerShell } from "@/components/patterns/DrawerShell";
import { MarkdownRenderer } from "@/components/renderers/MarkdownRenderer";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { formatUser } from "@/lib/formatUser";
import { CandidatePages } from "./CandidatePages";
import { LabeledBlock, MetaField, MetaGrid } from "./fields";
import { confidenceVariant, formatCategory } from "./helpers";
import { InsightLifecycle, InsightTables } from "./insightSections";
import { ObservedEntities } from "./ObservedEntities";
import { SupersedeDialog } from "./SupersedeDialog";

export function InsightDrawer({
  insight,
  onClose,
  userLabels,
  onNavigate,
}: {
  insight: Insight;
  onClose: () => void;
  userLabels: Record<string, string>;
  onNavigate?: (path: string) => void;
}) {
  const [reviewNotes, setReviewNotes] = useState(insight.review_notes ?? "");
  const updateStatus = useUpdateInsightStatus();

  const handleAction = useCallback(
    (status: string) => {
      updateStatus.mutate(
        { id: insight.id, status, reviewNotes: reviewNotes || undefined },
        { onSuccess: () => onClose() },
      );
    },
    [insight.id, reviewNotes, updateStatus, onClose],
  );

  return (
    <DrawerShell
      title="Insight Detail"
      onClose={onClose}
      busy={updateStatus.isPending}
      footer={
        <DrawerFooter
          insight={insight}
          notes={reviewNotes}
          onNotes={setReviewNotes}
          pending={updateStatus.isPending}
          error={updateStatus.error}
          onAction={handleAction}
          onSuperseded={onClose}
        />
      }
    >
      <MetaGrid>
        <MetaField label="ID" mono>
          {insight.id}
        </MetaField>
        <MetaField label="Created At">
          {new Date(insight.created_at).toLocaleString()}
        </MetaField>
        <MetaField label="Captured By" title={insight.captured_by}>
          {formatUser(insight.captured_by, userLabels[insight.captured_by])}
        </MetaField>
        <MetaField label="Persona">{insight.persona}</MetaField>
        <MetaField label="Category">{formatCategory(insight.category)}</MetaField>
        <MetaField label="Confidence">
          <StatusBadge variant={confidenceVariant(insight.confidence)}>
            {insight.confidence}
          </StatusBadge>
        </MetaField>
        <MetaField label="Status">
          <KnowledgeStatusBadge status={insight.status} />
        </MetaField>
        <MetaField label="Session ID" mono>
          {insight.session_id}
        </MetaField>
      </MetaGrid>

      <LabeledBlock label="Insight">
        <div className="rounded bg-muted p-3">
          <MarkdownRenderer content={insight.insight_text} bare />
        </div>
      </LabeledBlock>

      {isUndecided(insight) && (
        <CandidatePages insightId={insight.id} onNavigate={onNavigate} />
      )}

      <ObservedEntities observed={insight.observed_entities} />

      {insight.entity_urns.length > 0 && (
        <LabeledBlock label="Entity URNs">
          <div className="space-y-1">
            {insight.entity_urns.map((urn, i) => (
              <p key={i} className="break-all font-mono text-xs text-muted-foreground">
                {urn}
              </p>
            ))}
          </div>
        </LabeledBlock>
      )}

      <InsightTables insight={insight} />
      <InsightLifecycle insight={insight} userLabels={userLabels} />
    </DrawerShell>
  );
}

// isUndecided reports whether the insight's knowledge is still to be written:
// the pages it could change are of use until it is applied or turned down.
function isUndecided(insight: Insight): boolean {
  return insight.status === "pending" || insight.status === "approved";
}

// DrawerFooter is what a reviewer can do with the insight in its status: a
// pending one is approved or rejected; an applied one can be marked
// superseded when it goes out of date (#3022); a superseded one is only read.
function DrawerFooter({
  insight,
  notes,
  onNotes,
  pending,
  error,
  onAction,
  onSuperseded,
}: {
  insight: Insight;
  notes: string;
  onNotes: (v: string) => void;
  pending: boolean;
  error: Error | null;
  onAction: (status: string) => void;
  onSuperseded: () => void;
}) {
  if (insight.status === "applied") {
    return <AppliedActions insightId={insight.id} onSuperseded={onSuperseded} />;
  }
  if (insight.status === "superseded") {
    return (
      <p className="text-sm text-muted-foreground">Superseded insights don&apos;t come up in search.</p>
    );
  }
  return <ReviewActions notes={notes} onNotes={onNotes} pending={pending} error={error} onAction={onAction} />;
}

// AppliedActions offers the one decision left on an applied insight: marking
// it superseded, which takes it out of search and leaves its changeset applied.
function AppliedActions({
  insightId,
  onSuperseded,
}: {
  insightId: string;
  onSuperseded: () => void;
}) {
  const [open, setOpen] = useState(false);
  return (
    <div className="space-y-2">
      <p className="text-sm text-muted-foreground">
        This insight is applied. If it is out of date, mark it superseded: it leaves search, and
        the text it added stays where it is.
      </p>
      <Button variant="outline" onClick={() => setOpen(true)}>
        Mark superseded…
      </Button>
      {open && (
        <SupersedeDialog
          insightId={insightId}
          open={open}
          onOpenChange={setOpen}
          onDone={() => {
            setOpen(false);
            onSuperseded();
          }}
        />
      )}
    </div>
  );
}

// ReviewActions is the decision the drawer exists for: optional notes, then
// approve or reject. It is pinned below the detail so a reviewer never scrolls
// a long insight to find the two buttons.
function ReviewActions({
  notes,
  onNotes,
  pending,
  error,
  onAction,
}: {
  notes: string;
  onNotes: (v: string) => void;
  pending: boolean;
  /** Why the last decision was not saved (#3548). */
  error: Error | null;
  onAction: (status: string) => void;
}) {
  const notesId = useId();
  return (
    <div className="space-y-3">
      <div className="space-y-1.5">
        <Label htmlFor={notesId} className="text-xs text-muted-foreground">
          Review Notes
        </Label>
        <Textarea
          id={notesId}
          value={notes}
          onChange={(e) => onNotes(e.target.value)}
          placeholder="Optional review notes..."
          rows={3}
          className="field-sizing-fixed"
        />
      </div>
      {error && (
        <Alert variant="destructive">
          <AlertTitle>The decision was not saved</AlertTitle>
          <AlertDescription>{error.message}. Your review note is still here.</AlertDescription>
        </Alert>
      )}
      <div className="flex gap-2">
        <Button onClick={() => onAction("approved")} disabled={pending}>
          Approve
        </Button>
        <Button
          variant="destructive"
          onClick={() => onAction("rejected")}
          disabled={pending}
        >
          Reject
        </Button>
      </div>
    </div>
  );
}
