import { useRef, useState } from "react";
import { FolderKanban } from "lucide-react";
import {
  useDeleteProjectField,
  useProjectFields,
  useSaveProjectField,
  type ProjectField,
  type ProjectFieldType,
} from "@/api/portal/hooks/projects";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { errorText } from "@/pages/projects/projectFormat";
import { useFormInView } from "@/lib/useFormInView";
import { SettingsCard } from "./panels";

// ProjectFieldsCard is the fields every project carries (#2892), defined by
// an administrator for this deployment: a client, a billing code, a phase, a
// due date. Nothing is built in. A field with values keeps its type, and a
// choice keeps every option a project uses.

const TYPES: { value: ProjectFieldType; label: string }[] = [
  { value: "text", label: "Text" },
  { value: "long_text", label: "Paragraph" },
  { value: "choice", label: "Choice" },
  { value: "date", label: "Date" },
  { value: "person", label: "Person" },
  { value: "link", label: "Link" },
  { value: "connection", label: "Connection" },
];

const typeLabel = (t: ProjectFieldType) =>
  TYPES.find((x) => x.value === t)?.label ?? t;

interface Draft {
  id?: string;
  label: string;
  type: ProjectFieldType;
  visibility: "team" | "leads";
  required: boolean;
  /** A column of a parent's sub-projects table (#2987). */
  showInLists: boolean;
  options: string;
  help: string;
}

const blank: Draft = {
  label: "",
  type: "text",
  visibility: "team",
  required: false,
  showInLists: false,
  options: "",
  help: "",
};

const toDraft = (f: ProjectField): Draft => ({
  id: f.id,
  label: f.label,
  type: f.type,
  visibility: f.visibility,
  required: f.required,
  showInLists: !!f.show_in_lists,
  options: f.options.join(", "),
  help: f.help ?? "",
});

export function ProjectFieldsCard({ isReadOnly }: { isReadOnly: boolean }) {
  const { data, isLoading } = useProjectFields();
  const save = useSaveProjectField();
  const [draft, setDraft] = useState<Draft | null>(null);
  const [failure, setFailure] = useState<string | null>(null);
  const [deleting, setDeleting] = useState<ProjectField | null>(null);
  // The Add field button is hidden while the form is open, so Cancel returns
  // focus to the one rendered again (#3110).
  const addRef = useRef<HTMLButtonElement>(null);
  const formRef = useFormInView(draft !== null, { returnTo: addRef });
  const fail = (e: unknown) =>
    setFailure(errorText(e, "The field could not be saved"));

  const submit = () => {
    if (!draft) return;
    setFailure(null);
    const options = draft.options
      .split(",")
      .map((o) => o.trim())
      .filter(Boolean);
    save.mutate(
      {
        ...(draft.id ? { id: draft.id } : {}),
        label: draft.label.trim(),
        type: draft.type,
        visibility: draft.visibility,
        required: draft.required,
        show_in_lists: draft.showInLists,
        options,
        help: draft.help.trim(),
      },
      { onSuccess: () => setDraft(null), onError: fail },
    );
  };

  return (
    <SettingsCard
      icon={FolderKanban}
      title="Project fields"
      description="The fields every project carries in this deployment, such as a client, a billing code or a phase. Leads-only fields are seen and set by a project's Leads."
      action={
        !isReadOnly &&
        !draft && (
          <Button ref={addRef} size="sm" onClick={() => setDraft(blank)}>
            Add field
          </Button>
        )
      }
    >
      {isLoading ? (
        <p className="text-sm text-muted-foreground">Loading...</p>
      ) : (
        <div className="space-y-4">
          <FieldsTable
            fields={data?.fields ?? []}
            isReadOnly={isReadOnly}
            onEdit={(f) => setDraft(toDraft(f))}
            onDelete={setDeleting}
          />
          <DeleteFieldDialog
            field={deleting}
            onClose={() => setDeleting(null)}
            onError={fail}
          />
          {draft && (
            <div ref={formRef} className="scroll-mt-4">
              <FieldForm
                draft={draft}
                saving={save.isPending}
                onChange={setDraft}
                onSave={submit}
                onCancel={() => setDraft(null)}
              />
            </div>
          )}
          {failure && (
            <Alert variant="destructive">
              <AlertDescription>{failure}</AlertDescription>
            </Alert>
          )}
        </div>
      )}
    </SettingsCard>
  );
}

/** DeleteFieldDialog asks before a field is deleted, naming how many projects lose a value (#3097). */
function DeleteFieldDialog({
  field,
  onClose,
  onError,
}: {
  field: ProjectField | null;
  onClose: () => void;
  onError: (e: unknown) => void;
}) {
  const remove = useDeleteProjectField();
  return (
    <ConfirmDialog
      open={!!field}
      onOpenChange={(o) => !o && onClose()}
      title={`Delete ${field?.label ?? ""}?`}
      description={field ? usesText(field) : ""}
      confirmLabel="Delete field"
      destructive
      loading={remove.isPending}
      onConfirm={() => {
        if (!field) return;
        remove.mutate(field.id, {
          onSuccess: onClose,
          onError: (e) => {
            onClose();
            onError(e);
          },
        });
      }}
    />
  );
}

/** usesText says what deleting a field removes: the values projects hold for it (#3097). */
export function usesText(f: ProjectField): string {
  const n = f.uses;
  if (n === undefined) return `Deleting ${f.label} removes the value every project holds for it.`;
  if (n === 0) return `No project has a value for ${f.label}.`;
  const who = n === 1 ? "1 project has" : `${n.toLocaleString()} projects have`;
  return `${who} a value for ${f.label}. Deleting it removes ${n === 1 ? "that value" : "those values"}.`;
}

function FieldsTable({
  fields,
  isReadOnly,
  onEdit,
  onDelete,
}: {
  fields: ProjectField[];
  isReadOnly: boolean;
  onEdit: (f: ProjectField) => void;
  onDelete: (f: ProjectField) => void;
}) {
  if (fields.length === 0) {
    return (
      <p className="text-sm text-muted-foreground">
        No fields yet. A project has a name, a description, a team and its
        linked work until you add some.
      </p>
    );
  }
  // An administrator's list carries each field's count of projects.
  const counted = fields.some((f) => f.uses !== undefined);
  return (
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead>Field</TableHead>
          <TableHead>Type</TableHead>
          <TableHead>Who sees it</TableHead>
          <TableHead>Required</TableHead>
          {counted && <TableHead className="text-right">Projects</TableHead>}
          {!isReadOnly && (
            <TableHead>
              <span className="sr-only">Actions</span>
            </TableHead>
          )}
        </TableRow>
      </TableHeader>
      <TableBody>
        {fields.map((f) => (
          <TableRow key={f.id}>
            <TableCell className="whitespace-normal">
              <span className="font-medium">{f.label}</span>
              {f.type === "choice" && f.options.length > 0 && (
                <div className="text-xs text-muted-foreground">
                  {f.options.join(", ")}
                </div>
              )}
            </TableCell>
            <TableCell>{typeLabel(f.type)}</TableCell>
            <TableCell>
              {f.visibility === "leads" ? "Leads" : "The team"}
            </TableCell>
            <TableCell>{f.required ? "Yes" : "No"}</TableCell>
            {counted && (
              <TableCell className="text-right tabular-nums">
                {(f.uses ?? 0).toLocaleString()}
              </TableCell>
            )}
            {!isReadOnly && (
              <TableCell className="text-right">
                <Button variant="ghost" size="sm" onClick={() => onEdit(f)}>
                  Edit
                </Button>
                <Button
                  variant="ghost"
                  size="sm"
                  aria-label={`Delete ${f.label}`}
                  onClick={() => onDelete(f)}
                >
                  Delete
                </Button>
              </TableCell>
            )}
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

function FieldForm({
  draft,
  saving,
  onChange: setDraft,
  onSave: submit,
  onCancel,
}: {
  draft: Draft;
  saving: boolean;
  onChange: (d: Draft) => void;
  onSave: () => void;
  onCancel: () => void;
}) {
  return (
    <div className="max-w-xl space-y-3 rounded-lg border p-4">
      <div className="space-y-1">
        <Label htmlFor="pf-label">Label</Label>
        <Input
          id="pf-label"
          value={draft.label}
          onChange={(e) => setDraft({ ...draft, label: e.target.value })}
        />
      </div>
      <div className="grid gap-3 sm:grid-cols-2">
        <div className="space-y-1">
          <Label htmlFor="pf-type">Type</Label>
          <select
            id="pf-type"
            className="h-9 w-full rounded-md border bg-background px-2 text-sm"
            value={draft.type}
            onChange={(e) =>
              setDraft({ ...draft, type: e.target.value as ProjectFieldType })
            }
          >
            {TYPES.map((t) => (
              <option key={t.value} value={t.value}>
                {t.label}
              </option>
            ))}
          </select>
        </div>
        <div className="space-y-1">
          <Label htmlFor="pf-visibility">Who sees it</Label>
          <select
            id="pf-visibility"
            className="h-9 w-full rounded-md border bg-background px-2 text-sm"
            value={draft.visibility}
            onChange={(e) =>
              setDraft({
                ...draft,
                visibility: e.target.value as Draft["visibility"],
              })
            }
          >
            <option value="team">The team</option>
            <option value="leads">Leads</option>
          </select>
        </div>
      </div>
      {draft.type === "choice" && (
        <div className="space-y-1">
          <Label htmlFor="pf-options">Choices, separated by commas</Label>
          <Input
            id="pf-options"
            value={draft.options}
            onChange={(e) => setDraft({ ...draft, options: e.target.value })}
          />
        </div>
      )}
      <div className="space-y-1">
        <Label htmlFor="pf-help">Help (optional)</Label>
        <Input
          id="pf-help"
          value={draft.help}
          onChange={(e) => setDraft({ ...draft, help: e.target.value })}
        />
      </div>
      <label className="flex items-center gap-2 text-sm">
        <input
          type="checkbox"
          checked={draft.required}
          onChange={(e) => setDraft({ ...draft, required: e.target.checked })}
        />
        Required when a project is made
      </label>
      <label className="flex items-center gap-2 text-sm">
        <input
          type="checkbox"
          checked={draft.showInLists}
          onChange={(e) => setDraft({ ...draft, showInLists: e.target.checked })}
        />
        Show in lists of sub-projects
      </label>
      <div className="flex gap-2">
        <Button
          size="sm"
          onClick={submit}
          disabled={!draft.label.trim() || saving}
        >
          Save field
        </Button>
        <Button size="sm" variant="outline" onClick={onCancel}>
          Cancel
        </Button>
      </div>
    </div>
  );
}
