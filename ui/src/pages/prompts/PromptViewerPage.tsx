import { useState, useEffect, useMemo, useCallback } from "react";
import { AttributesCard } from "@/components/attributes/AttributesCard";
import { ItemProjectsLine } from "@/components/projects/ItemProjectsLine";
import { useUnsavedChangesGuard } from "@/lib/navigationGuard";
import { MessageSquare } from "lucide-react";
import { useMarkReadAbout, useMyPrompts, useUpdateMyPrompt, useDeleteMyPrompt, useCreateAsset, useSharedPrompts } from "@/api/portal/hooks";
import { KnowledgeBacklinks } from "@/components/knowledge/KnowledgeBacklinks";
import { useAuthStore } from "@/stores/auth";
import { ShareDialog } from "@/components/ShareDialog";
import { LoadingIndicator } from "@/components/LoadingIndicator";
import { EmptyState } from "@/components/patterns/EmptyState";
import { Button } from "@/components/ui/button";
import { validatePromptName, isPromptNameConflict } from "./promptName";
import type { Prompt } from "@/api/admin/types";
import { extractPromptArguments } from "./promptArguments";
import { PromptViewerHeader } from "./viewer/PromptViewerHeader";
import { PromptEditForm } from "./viewer/PromptEditForm";
import { PromptReadView } from "./viewer/PromptReadView";
import { DeletePromptDialog } from "./viewer/DeletePromptDialog";
import { PromptNotices } from "./viewer/PromptNotices";
import { RequestPromotionDialog } from "./viewer/RequestPromotionDialog";
import { InvocationHelp } from "./viewer/InvocationHelp";
import { VersionHistory } from "./viewer/VersionHistory";
import { CollectionPicker } from "./viewer/CollectionPicker";
import { AttachmentsPanel } from "./viewer/AttachmentsPanel";
import { usePromotionRequest } from "./viewer/usePromotionRequest";
import type { EditForm, ViewMode } from "./viewer/types";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { NoAccess } from "@/components/access/RequestAccessPanel";

interface Props {
  promptId: string;
  onNavigate: (path: string) => void;
  onBack: () => void;
}

export function PromptViewerPage({ promptId, onNavigate, onBack }: Props) {
  const { data, isLoading } = useMyPrompts();
  const { data: sharedData } = useSharedPrompts();
  const updateMutation = useUpdateMyPrompt();
  const deleteMutation = useDeleteMyPrompt();
  const createAssetMutation = useCreateAsset();
  const portal = usePortalAccess();
  const myEmail = useAuthStore((s) => s.user?.email) ?? "";

  const prompt = useMemo<Prompt | undefined>(() => {
    // Include prompts shared with the user so a "Shared With Me" prompt opens
    // here (it is not in the caller's own personal/available lists).
    const shared = (sharedData ?? []).map((s) => s.prompt);
    return [...(data?.personal ?? []), ...(data?.available ?? []), ...shared].find((p) => p.id === promptId);
  }, [data, sharedData, promptId]);
  useMarkReadAbout(prompt?.id);

  // Owner = a personal prompt the current user owns. A prompt shared with the
  // user is also personal-scoped but owned by someone else, so it is read-only.
  const isOwner = prompt?.scope === "personal" && prompt?.owner_email === myEmail;
  const isAdmin = useAuthStore((s) => s.isAdmin)();
  const canShare = useAuthStore((s) => s.canShare());
  // Placement rule (#1010), mirrored server-side: owners organize their own
  // prompts, admins organize shared (and any non-system) prompts.
  const canOrganize = prompt?.source !== "system" && (isOwner || isAdmin);

  const [viewMode, setViewMode] = useState<ViewMode>("preview");
  const [editing, setEditing] = useState(false);
  const [form, setForm] = useState<EditForm>({ name: "", display_name: "", description: "", content: "", category: "", tags: [], arguments: [] });
  const [error, setError] = useState<string | null>(null);
  const [nameConflict, setNameConflict] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [shareOpen, setShareOpen] = useState(false);
  const [saveAsAssetNotice, setSaveAsAssetNotice] = useState<{ assetId: string; name: string } | null>(null);
  const promotion = usePromotionRequest(prompt);

  // Reset edit form when prompt loads/changes.
  useEffect(() => {
    if (prompt && !editing) {
      setForm({
        name: prompt.name,
        display_name: prompt.display_name,
        description: prompt.description,
        content: prompt.content,
        category: prompt.category,
        tags: prompt.tags ?? [],
        arguments: prompt.arguments ?? [],
      });
    }
  }, [prompt, editing]);

  // Live-sync the arguments table with the content textarea: new {{name}}
  // placeholders typed in content appear as new rows; placeholders removed
  // from content drop out; descriptions and required flags the user has
  // edited in place are preserved across content edits.
  const handleContentChange = useCallback((next: string) => {
    setForm((prev) => ({
      ...prev,
      content: next,
      arguments: extractPromptArguments(next, prev.arguments),
    }));
  }, []);

  const updateArgField = useCallback(
    (name: string, patch: Partial<Prompt["arguments"][number]>) => {
      setForm((prev) => ({
        ...prev,
        arguments: prev.arguments.map((a) => (a.name === name ? { ...a, ...patch } : a)),
      }));
    },
    [],
  );

  const handleSave = useCallback(() => {
    if (!prompt) return;
    setError(null);
    setNameConflict(null);
    updateMutation.mutate(
      { id: prompt.id, ...form },
      {
        onSuccess: () => {
          setEditing(false);
        },
        onError: (err) => {
          const msg = err instanceof Error ? err.message : "Save failed";
          if (isPromptNameConflict(msg)) {
            setNameConflict("That name is already taken.");
          } else {
            setError(msg);
          }
        },
      },
    );
  }, [prompt, form, updateMutation]);

  const handleDelete = useCallback(() => {
    if (!prompt) return;
    setError(null);
    deleteMutation.mutate(prompt.id, {
      onSuccess: () => {
        setDeleteOpen(false);
        onBack();
      },
      onError: (err) => {
        setError(err instanceof Error ? err.message : "Delete failed");
      },
    });
  }, [prompt, deleteMutation, onBack]);

  const handleCopyContent = useCallback(async () => {
    if (!prompt) return;
    try {
      await navigator.clipboard.writeText(prompt.content);
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    } catch {
      // best-effort
    }
  }, [prompt]);

  const handleSaveAsAsset = useCallback(() => {
    if (!prompt) return;
    setError(null);
    const name = (prompt.display_name || prompt.name).trim() || "Prompt";
    const description = prompt.description || `Snapshot of prompt "${prompt.name}"`;
    createAssetMutation.mutate(
      {
        name,
        description,
        content_type: "text/markdown",
        content: prompt.content,
        tags: prompt.category ? ["prompt", prompt.category] : ["prompt"],
      },
      {
        onSuccess: (asset) => {
          setSaveAsAssetNotice({ assetId: asset.id, name: asset.name });
        },
        onError: (err) => {
          setError(err instanceof Error ? err.message : "Save as asset failed");
        },
      },
    );
  }, [prompt, createAssetMutation]);

  const handleShare = useCallback(() => {
    if (!prompt) return;
    setError(null);
    // Share the prompt natively: the recipient gets a real, runnable prompt
    // (served over MCP as shared-<name>), not a markdown-asset snapshot. The
    // markdown export remains available as the separate "Save as Asset" action.
    setShareOpen(true);
  }, [prompt]);

  // The edit form registers with the unsaved-changes guard, so a sidebar link,
  // a tab close or a reload asks before an unsaved edit is lost (#2268).
  const dirty = Boolean(
    prompt &&
      editing &&
      (form.name !== prompt.name ||
        form.display_name !== prompt.display_name ||
        form.description !== prompt.description ||
        form.content !== prompt.content ||
        form.category !== prompt.category),
  );
  useUnsavedChangesGuard(dirty);

  if (isLoading) {
    return <LoadingIndicator />;
  }

  if (!prompt) {
    // A prompt this reader cannot open offers a request to its owner (#2090).
    return (
      <NoAccess
        type="prompt"
        id={promptId}
        notFound={
          <EmptyState
            icon={MessageSquare}
            action={
              <Button variant="outline" size="sm" onClick={onBack}>
                Back
              </Button>
            }
          >
            Prompt not found
          </EmptyState>
        }
      />
    );
  }

  return (
    <div className="space-y-4">
      <PromptViewerHeader
        prompt={prompt}
        editing={editing}
        isOwner={isOwner}
        copied={copied}
        createAssetPending={createAssetMutation.isPending}
        updatePending={updateMutation.isPending}
        saveDisabled={!dirty || updateMutation.isPending || validatePromptName(form.name) !== null}
        onBack={onBack}
        onCopyContent={handleCopyContent}
        onSaveAsAsset={portal.assets === "own" ? handleSaveAsAsset : undefined}
        onShare={canShare ? handleShare : undefined}
        onRequestPromotion={promotion.openDialog}
        onEdit={() => setEditing(true)}
        onDeleteRequest={() => setDeleteOpen(true)}
        onSave={handleSave}
        onCancel={() => { setEditing(false); setError(null); }}
      />

      {!editing && <ItemProjectsLine kind="prompt" id={prompt.id} name={prompt.display_name || prompt.name} onNavigate={onNavigate} />}
      {canOrganize && !editing && <CollectionPicker prompt={prompt} />}

      <KnowledgeBacklinks urn={`mcp:prompt:${promptId}`} onNavigate={onNavigate} />

      {/* Notices */}
      <PromptNotices
        error={error}
        saveAsAssetNotice={saveAsAssetNotice}
        onOpenAsset={(assetId) => onNavigate(`/assets/${assetId}`)}
        onDismissNotice={() => setSaveAsAssetNotice(null)}
      />

      {editing ? (
        <PromptEditForm
          prompt={prompt}
          form={form}
          setForm={setForm}
          nameConflict={nameConflict}
          setNameConflict={setNameConflict}
          onContentChange={handleContentChange}
          updateArgField={updateArgField}
        />
      ) : (
        <>
          <PromptReadView prompt={prompt} viewMode={viewMode} setViewMode={setViewMode} />
          <AttributesCard kind="prompt" id={prompt.id} onNavigate={onNavigate} />
          {prompt.source !== "system" && (
            <AttachmentsPanel prompt={prompt} canEdit={canOrganize} />
          )}
          <InvocationHelp prompt={prompt} />
          {prompt.source !== "system" && <VersionHistory prompt={prompt} />}
        </>
      )}

      {/* Delete confirmation modal */}
      {deleteOpen && (
        <DeletePromptDialog
          prompt={prompt}
          pending={deleteMutation.isPending}
          onCancel={() => setDeleteOpen(false)}
          onConfirm={handleDelete}
        />
      )}

      {/* Native prompt share dialog */}
      <ShareDialog
        target={{
          type: "prompt",
          id: prompt.id,
          name: (prompt.display_name || prompt.name).trim(),
          ownerEmail: prompt.owner_email ?? "",
        }}
        open={shareOpen}
        onOpenChange={setShareOpen}
      />

      {/* Request promotion dialog */}
      {promotion.open && (
        <RequestPromotionDialog
          myPersona={promotion.myPersona}
          promoteScope={promotion.scope}
          setPromoteScope={promotion.setScope}
          promoteError={promotion.error}
          pending={promotion.pending}
          onCancel={promotion.close}
          onSubmit={promotion.submit}
        />
      )}
    </div>
  );
}
