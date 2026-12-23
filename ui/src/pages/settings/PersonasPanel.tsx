import { useState, useEffect, useCallback, useMemo, useRef } from "react";
import { LoadFailed } from "@/components/patterns/LoadFailed";
import { useUnsavedChangesGuard } from "@/lib/navigationGuard";
import {
  usePersonas,
  usePersonaDetail,
  useDeletePersona,
  useSystemInfo,
} from "@/api/admin/hooks";
import type { PersonaDetail } from "@/api/admin/types";
import { Users } from "lucide-react";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { hasReferences, type PersonaReferences } from "@/api/admin/types";
import { referenceLines } from "./persona/AccessSummary";
import { EmptyState } from "@/components/patterns/EmptyState";
import { Badge } from "@/components/ui/badge";
import { PersonaEditor, type PersonaDraft } from "./PersonaEditor";
import {
  DetailList,
  DetailListAddButton,
  DetailListEmpty,
  DetailListItem,
  MasterDetail,
} from "./MasterDetail";
import { emptyText, ToolPersonasHeader, useToolPersonas } from "./personasForTool";
import { resolvePortal } from "@/lib/portalAccess";

function emptyDraft(): PersonaDraft {
  return {
    name: "",
    displayName: "",
    description: "",
    roles: [],
    allowTools: [],
    denyTools: [],
    allowConnections: [],
    denyConnections: [],
    apiRoutes: [],
    priority: 0,
    descriptionPrefix: "",
    descriptionOverride: "",
    agentInstructionsSuffix: "",
    agentInstructionsOverride: "",
    serviceAccount: false,
    portal: resolvePortal(),
    external: false,
    allowSharing: true,
    messagePeople: false,
  };
}

function detailToDraft(d: PersonaDetail): PersonaDraft {
  return {
    name: d.name,
    displayName: d.display_name,
    description: d.description ?? "",
    roles: [...d.roles],
    allowTools: [...d.allow_tools],
    denyTools: [...d.deny_tools],
    allowConnections: [...(d.allow_connections ?? [])],
    denyConnections: [...(d.deny_connections ?? [])],
    // Copied out of the detail rather than dropped: a persona defined in a
    // file with api_routes keeps them through an edit here, which is the whole
    // of the defect (#1479).
    apiRoutes: (d.api_routes ?? []).map((r) => ({ ...r })),
    priority: d.priority,
    descriptionPrefix: d.context?.description_prefix ?? "",
    descriptionOverride: d.context?.description_override ?? "",
    agentInstructionsSuffix: d.context?.agent_instructions_suffix ?? "",
    agentInstructionsOverride: d.context?.agent_instructions_override ?? "",
    serviceAccount: d.service_account ?? false,
    portal: resolvePortal(d.portal),
    external: d.external ?? false,
    allowSharing: d.allow_sharing ?? true,
    messagePeople: d.message_people ?? false,
  };
}

function sourceNoteFor(
  detail: PersonaDetail,
  isReadOnly: boolean,
): string | null {
  if (isReadOnly) {
    return "Personas are loaded from the config file in this deployment. Changes made here will not persist; manage personas by updating the config file.";
  }
  if (detail.source === "both") {
    return "This persona is managed in the database. A fallback version also exists in the config file and can be removed once database management is confirmed.";
  }
  if (detail.source === "file") {
    return "This persona is defined in the config file. Editing will create a database override.";
  }
  return null;
}

// ---------------------------------------------------------------------------
// PersonasPanel: list (left) + always-on editor (right)
// ---------------------------------------------------------------------------

// personaFromURL is the persona a link asked to open, or null.
function personaFromURL(): string | null {
  if (typeof window === "undefined") return null;
  return new URLSearchParams(window.location.search).get("persona");
}

type ListedPersona = NonNullable<ReturnType<typeof usePersonas>["data"]>["personas"][number];

function PersonaRow({ persona: p }: { persona: ListedPersona }) {
  return (
    <>
      <span className="flex items-center gap-1.5">
        <span className="truncate text-sm font-medium">{p.display_name}</span>
        {/* Where the persona is defined decides whether an edit persists, so
            the source rides the same info/muted pair the rest of the admin
            surfaces use for "database" vs "file". */}
        {p.source && (
          <Badge variant={p.source === "file" ? "muted" : "info"} className="rounded px-1">
            {p.source === "file" ? "file" : "database"}
          </Badge>
        )}
      </span>
      <span className="truncate font-mono text-xs text-muted-foreground">{p.name}</span>
      <span className="mt-1 flex items-center gap-3 text-xs text-muted-foreground">
        <span>{p.roles.length} roles</span>
        <span>{p.tool_count} tools</span>
      </span>
    </>
  );
}

export function PersonasPanel() {
  const { data: systemInfo } = useSystemInfo();
  const isReadOnly = systemInfo?.config_mode === "file";
  const { data: personaList, isLoading, isError, refetch } = usePersonas();
  const personas = useMemo(() => personaList?.personas ?? [], [personaList]);
  const deleteMutation = useDeletePersona();
  // A tool's page links here for the personas whose rules decide about it (#3551).
  const forTool = useToolPersonas(personas);
  const firstListed = forTool.listed[0]?.name;

  // A link can name the persona to open (`?persona=<name>`): the Indexing
  // page's Top callers list links each persona to its editor (#1980).
  const [selected, setSelected] = useState<string | null>(personaFromURL);
  const [isCreating, setIsCreating] = useState(false);
  const [draft, setDraft] = useState<PersonaDraft>(emptyDraft());
  const [dirty, setDirty] = useState(false);
  useUnsavedChangesGuard(dirty);
  const [confirmDelete, setConfirmDelete] = useState(false);
  // What other objects still name the selected persona, from the editor's
  // summary: a delete lists them and confirms past them (#2257).
  const [references, setReferences] = useState<PersonaReferences | undefined>(undefined);
  const [pendingNav, setPendingNav] = useState<(() => void) | null>(null);

  const { data: detail } = usePersonaDetail(isCreating ? null : selected);

  // Auto-select the first persona on first load.
  useEffect(() => {
    if (!selected && !isCreating && !forTool.waiting && firstListed) {
      setSelected(firstListed);
    }
  }, [firstListed, forTool.waiting, selected, isCreating]);

  // A persona a link named that does not exist is replaced by the first one,
  // once, when the list arrives. Only the linked name is checked: a persona
  // just created is selected before the refetched list carries it.
  const linked = useRef(selected);
  useEffect(() => {
    if (!linked.current || personas.length === 0) return;
    if (!personas.some((p) => p.name === linked.current)) {
      setSelected(personas[0]?.name ?? null);
    }
    linked.current = null;
  }, [personas]);

  // Sync draft from detail whenever a new persona is loaded and the user hasn't
  // started editing.
  useEffect(() => {
    if (detail && !dirty && !isCreating) {
      setDraft(detailToDraft(detail));
    }
  }, [detail, dirty, isCreating]);

  const handleSelect = useCallback(
    (name: string) => {
      const apply = () => {
        setSelected(name);
        setIsCreating(false);
        setDirty(false);
      };
      if (dirty) {
        setPendingNav(() => apply);
        return;
      }
      apply();
    },
    [dirty],
  );

  const handleCreate = useCallback(() => {
    const apply = () => {
      setSelected(null);
      setDraft(emptyDraft());
      setIsCreating(true);
      setDirty(false);
    };
    if (dirty) {
      setPendingNav(() => apply);
      return;
    }
    apply();
  }, [dirty]);

  const handleCancel = useCallback(() => {
    if (isCreating) {
      setIsCreating(false);
      if (personas.length > 0 && personas[0]) {
        setSelected(personas[0].name);
      }
      setDirty(false);
      return;
    }
    if (detail) {
      setDraft(detailToDraft(detail));
    }
    setDirty(false);
  }, [isCreating, detail, personas]);

  const handleSaved = useCallback(() => {
    if (isCreating) {
      setIsCreating(false);
      setSelected(draft.name);
    }
    setDirty(false);
  }, [isCreating, draft.name]);

  const handleDelete = useCallback(() => {
    if (!detail) return;
    deleteMutation.mutate({ name: detail.name, confirm: !!references && hasReferences(references) }, {
      onSuccess: () => {
        setConfirmDelete(false);
        setSelected(null);
        setDirty(false);
      },
    });
  }, [detail, deleteMutation, references]);

  const updateDraft = useCallback(
    (partial: Partial<PersonaDraft>) => {
      if (isReadOnly) return;
      setDraft((prev) => ({ ...prev, ...partial }));
      setDirty(true);
    },
    [isReadOnly],
  );

  if (isLoading) {
    return (
      <div className="flex h-full items-center justify-center text-sm text-muted-foreground">
        Loading personas...
      </div>
    );
  }
  if (isError && !personaList) {
    return <LoadFailed className="m-4" title="The personas could not be loaded" onRetry={() => void refetch()} />;
  }

  const canDelete = Boolean(
    detail &&
    !isReadOnly &&
    !isCreating &&
    detail.name !== "admin" &&
    detail.source !== "file",
  );

  return (
    <MasterDetail backLabel="All personas"
      list={
        <DetailList
          header={forTool.tool && <ToolPersonasHeader view={forTool} />}
          footer={
            !isReadOnly && (
              <DetailListAddButton
                active={isCreating}
                label="New Persona"
                onClick={handleCreate}
              />
            )
          }
        >
          {forTool.listed.map((p) => (
            <DetailListItem
              key={p.name}
              selected={selected === p.name && !isCreating}
              onClick={() => handleSelect(p.name)}
            >
              <PersonaRow persona={p} />
            </DetailListItem>
          ))}
          {forTool.listed.length === 0 && (
            <DetailListEmpty>{emptyText(forTool)}</DetailListEmpty>
          )}
        </DetailList>
      }
    >
      {isCreating ? (
        <PersonaEditor
          key="__create__"
          draft={draft}
          onUpdate={updateDraft}
          onSave={handleSaved}
          onCancel={handleCancel}
          isCreate
          dirty={dirty}
          selectedName={null}
        />
      ) : selected && detail ? (
        <PersonaEditor
          key={selected}
          draft={draft}
          onUpdate={updateDraft}
          onSave={handleSaved}
          onCancel={handleCancel}
          isCreate={false}
          dirty={dirty}
          selectedName={selected}
          canDelete={canDelete}
          onDelete={() => setConfirmDelete(true)}
          onReferences={setReferences}
          sourceNote={sourceNoteFor(detail, isReadOnly)}
          isReadOnly={isReadOnly}
        />
      ) : !selected ? (
        <div className="flex h-full items-center justify-center p-6">
          <EmptyState icon={Users} className="w-full max-w-sm">
            Select a persona or create a new one
          </EmptyState>
        </div>
      ) : (
        <div className="flex h-full items-center justify-center text-sm text-muted-foreground">
          Loading...
        </div>
      )}

      <ConfirmDialog
        open={pendingNav !== null}
        onOpenChange={(open) => {
          if (!open) setPendingNav(null);
        }}
        destructive
        title="Discard unsaved changes?"
        description="You have unsaved changes to this persona. If you continue, your edits will be lost."
        confirmLabel="Discard"
        onConfirm={() => {
          const apply = pendingNav;
          setPendingNav(null);
          apply?.();
        }}
      />

      {detail && (
        <ConfirmDialog
          open={confirmDelete}
          onOpenChange={setConfirmDelete}
          destructive
          title="Delete Persona"
          description={
            <>
              {detail.source === "both"
                ? `Are you sure you want to remove the database override for "${detail.display_name}"? It will revert to the version defined in the config file.`
                : `Are you sure you want to delete "${detail.display_name}"? This cannot be undone.`}
              {references && hasReferences(references) && (
                <span className="mt-3 block">
                  These still name it, and a persona created later under the same name gets them:
                  <span className="mt-1 block">
                    {referenceLines(references).map((r) => (
                      <span key={r.text} className="block">
                        {r.text}
                      </span>
                    ))}
                  </span>
                </span>
              )}
            </>
          }
          confirmLabel="Delete"
          loading={deleteMutation.isPending}
          onConfirm={handleDelete}
        />
      )}
    </MasterDetail>
  );
}
