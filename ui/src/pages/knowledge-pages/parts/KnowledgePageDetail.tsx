import { refOf } from "@/lib/refScheme";
import { useState } from "react";
import { Pencil, Trash2, History } from "lucide-react";
import { useKnowledgePage, useDeleteKnowledgePage } from "@/api/portal/hooks";
import type { KnowledgePage } from "@/api/portal/types";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { MarkdownRenderer } from "@/components/renderers/MarkdownRenderer";
import { BuiltinBadge } from "@/components/knowledge/BuiltinBadge";
import { PageHeader } from "@/components/patterns/PageHeader";
import { AttributesCard } from "@/components/attributes/AttributesCard";
import { ItemProjectsLine } from "@/components/projects/ItemProjectsLine";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { useBodyRefs } from "@/components/knowledge/useBodyRefs";
import { markdownToPlainText } from "@/lib/markdownText";
import { RelatedPanel } from "@/components/knowledge/RelatedPanel";
import { LineagePanel } from "@/components/knowledge/LineagePanel";
import { RefPicker } from "@/components/knowledge/RefPicker";
import { KnowledgeBacklinks } from "@/components/knowledge/KnowledgeBacklinks";
import { FeedbackButton } from "@/components/feedback/FeedbackButton";
import { KnowledgePageHistory } from "./KnowledgePageHistory";

/**
 * KnowledgePageDetail renders one page. `addressKey` is what the route carried,
 * which is the page's id or its slug: the read route resolves either, so a link
 * naming a page by slug opens it (#1696). Everything below the read is keyed on
 * the resolved `page.id`, because the panels beside the body (related, lineage,
 * backlinks, references, history, remove) are id-only routes.
 */
export function KnowledgePageDetail({
  id: addressKey,
  canEdit,
  onNavigate,
  onBack,
  onEdit,
  onDeleted,
}: {
  id: string;
  canEdit: boolean;
  onNavigate?: (path: string) => void;
  onBack: () => void;
  onEdit: () => void;
  onDeleted: () => void;
}) {
  const { data: page, isLoading, isError } = useKnowledgePage(addressKey);
  const del = useDeleteKnowledgePage();
  const [showHistory, setShowHistory] = useState(false);
  const [confirmRemove, setConfirmRemove] = useState(false);
  // Resolve the body's inline entity references to display names for the chips (#664).
  const resolvedRefs = useBodyRefs(page?.body);

  if (isLoading) return <p className="text-sm text-muted-foreground">Loading...</p>;
  if (isError || !page) {
    return (
      <Alert variant="destructive">
        <AlertDescription>Knowledge page not found.</AlertDescription>
      </Alert>
    );
  }

  const id = page.id;

  return (
    <div className="space-y-4">
      <PageHeader
        backLabel="Back"
        onBack={onBack}
        title={page.title}
        subtitle={pageSubtitle(page)}
        actions={
          <DetailActions
            id={id}
            canEdit={canEdit}
            builtin={!!page.builtin}
            removing={del.isPending}
            onToggleHistory={() => setShowHistory((v) => !v)}
            onEdit={onEdit}
            onRemove={() => setConfirmRemove(true)}
          />
        }
      />

      <PageIntro page={page} />
      {onNavigate && (
        <>
          <ItemProjectsLine kind="knowledge_page" id={id} name={page.title} onNavigate={onNavigate} />
          <AttributesCard kind="knowledge_page" id={id} onNavigate={onNavigate} />
        </>
      )}

      {showHistory && <KnowledgePageHistory id={id} onClose={() => setShowHistory(false)} />}

      {/* The article is the card the body is read in, so the renderer is `bare`:
          its own default box inside this one drew a second border and doubled
          the padding. */}
      <article className="rounded-xl border bg-card p-6 shadow-sm" data-feedback-anchorable>
        <MarkdownRenderer content={page.body} refs={resolvedRefs} onNavigate={onNavigate} bare vendor={!!page.vendor_catalog} />
      </article>

      <RelatedPanel pageId={id} onNavigate={onNavigate} />
      <KnowledgeBacklinks urn={refOf("knowledge_page", id)} onNavigate={onNavigate} />
      {canEdit && <LineagePanel pageId={id} />}
      {canEdit && <RefPicker pageId={id} onNavigate={onNavigate} />}

      <ConfirmDialog
        open={confirmRemove}
        onOpenChange={setConfirmRemove}
        {...removeDialogCopy(page)}
        destructive
        loading={del.isPending}
        // A failed remove keeps the dialog open, so it has to say why: without
        // this the button simply stops doing anything.
        error={del.isError ? removeError(del.error) : undefined}
        onConfirm={() => del.mutate(id, { onSuccess: onDeleted })}
      />
    </div>
  );
}

/** pageSubtitle is the page's version and who changed it last; a vendor page
 * says whose it is. */
export function pageSubtitle(page: KnowledgePage): string {
  if (page.vendor_catalog) {
    const updated = new Date(page.updated_at).toLocaleDateString([], { month: "short", day: "numeric" });
    return `From ${page.vendor || page.vendor_catalog} · read-only · Version ${page.current_version} · updated ${updated}`;
  }
  return `v${page.current_version}${page.updated_by ? ` · last edited by ${page.updated_by}` : ""}`;
}

/** removeError is what to tell the reader when the remove itself failed. */
function removeError(err: unknown): string {
  return err instanceof Error ? err.message : "Remove failed.";
}

/**
 * removeDialogCopy is what the confirm dialog says: a built-in page (#1390) is
 * hidden, not removed — the reconcile respects the hide across upgrades, and
 * Restore built-in on the Knowledge list is the way back.
 */
function removeDialogCopy(page: KnowledgePage): {
  title: string;
  description: string;
  confirmLabel: string;
} {
  if (page.vendor_catalog) {
    return {
      title: `Hide "${page.title}"?`,
      description: `This page comes from ${page.vendor || page.vendor_catalog}. Hiding it removes it from search on this deployment, and the vendor's updates will not bring it back. Restore it from the catalog's Knowledge section in Admin.`,
      confirmLabel: "Hide",
    };
  }
  if (page.builtin) {
    return {
      title: `Hide "${page.title}"?`,
      description:
        "This is the platform's built-in documentation. Hiding it removes it from search on this deployment, and upgrades will not bring it back. You can write your own page on the topic, and Restore built-in on the Knowledge list brings it back.",
      confirmLabel: "Hide",
    };
  }
  return {
    title: `Remove "${page.title}"?`,
    description: "It will no longer appear in search.",
    confirmLabel: "Remove",
  };
}

/**
 * DetailActions is the page's own verbs. Feedback is open to any authenticated
 * user; apply_knowledge holders (canEdit) also moderate it and own the page.
 */
function DetailActions({
  id,
  canEdit,
  builtin,
  removing,
  onToggleHistory,
  onEdit,
  onRemove,
}: {
  id: string;
  canEdit: boolean;
  builtin: boolean;
  removing: boolean;
  onToggleHistory: () => void;
  onEdit: () => void;
  onRemove: () => void;
}) {
  return (
    <>
      <FeedbackButton target={{ type: "knowledge_page", id }} canModerate={canEdit} />
      {canEdit && (
        <>
          <Button variant="outline" size="sm" onClick={onToggleHistory}>
            <History /> History
          </Button>
          {/* A built-in page is the platform's own documentation, reconciled
              from the release at startup: an edit would be overwritten, so the
              server refuses it and the button is not offered. Remove stays —
              hiding the page is how a deployment supersedes it. */}
          {!builtin && (
            <Button variant="outline" size="sm" onClick={onEdit}>
              <Pencil /> Edit
            </Button>
          )}
          <Button
            variant="outline"
            size="sm"
            className="text-destructive hover:bg-destructive/10 hover:text-destructive"
            onClick={onRemove}
            disabled={removing}
          >
            <Trash2 /> {builtin ? "Hide" : "Remove"}
          </Button>
        </>
      )}
    </>
  );
}

/** PageIntro is what the page says it is about, and what it files under. */
function PageIntro({ page }: { page: KnowledgePage }) {
  const tags = page.tags ?? [];
  return (
    <div className="space-y-2">
      {page.builtin && <BuiltinBadge vendor={page.vendor_catalog ? page.vendor : undefined} />}
      {page.summary && (
        <p className="max-w-3xl text-muted-foreground">{markdownToPlainText(page.summary)}</p>
      )}
      {tags.length > 0 && (
        <div className="flex flex-wrap gap-1.5">
          {tags.map((tag) => (
            <Badge key={tag} variant="muted">
              {tag}
            </Badge>
          ))}
        </div>
      )}
    </div>
  );
}
