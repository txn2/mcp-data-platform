import { useState, type ReactNode } from "react";
import { Users } from "lucide-react";
import {
  useCombinePreview,
  usePersonasSettings,
  usePutPersonasSettings,
} from "@/api/admin/hooks";
import type { CombineChange, CombineMode } from "@/api/admin/types";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { SettingsCard } from "./panels";
import { SettingsWait, UpdatedByMeta } from "./settingsChrome";

// PersonasSettingsCard is Settings > Personas (#2882): whether a person
// whose roles grant several personas holds the highest priority one or all
// of them, and, before switching, who the switch changes.

const MODES: { value: CombineMode; label: string; help: string }[] = [
  {
    value: "priority",
    label: "Use the highest priority persona",
    help: "The person gets one persona: the one with the highest priority.",
  },
  {
    value: "all",
    label: "Combine every persona their roles grant",
    help: "The person gets everything any of their personas allows, each persona evaluated on its own.",
  },
];

export function PersonasSettingsCard({ isReadOnly }: { isReadOnly: boolean }) {
  const { data, isLoading, error, refetch } = usePersonasSettings();
  const [chosen, setChosen] = useState<CombineMode | null>(null);
  const saved = data?.combine ?? "priority";
  const draft = chosen ?? saved;
  const switching = draft !== saved;
  const preview = useCombinePreview(draft, switching);
  const put = usePutPersonasSettings();

  return (
    <SettingsCard
      icon={Users}
      title="Personas"
      description="When someone's roles grant more than one persona."
    >
      {isLoading || !data ? (
        <SettingsWait failed={!!error} onRetry={() => void refetch()} />
      ) : (
        <CombineForm
          isReadOnly={isReadOnly}
          saved={saved}
          draft={draft}
          onChoose={setChosen}
          preview={switching ? <Preview mode={draft} changes={preview.data?.changes} loading={preview.isLoading} /> : null}
          failed={!!put.error}
          saving={put.isPending}
          onSave={() => put.mutate(draft, { onSuccess: () => setChosen(null) })}
          updatedBy={data?.updated_by}
          updatedAt={data?.updated_at}
        />
      )}
    </SettingsCard>
  );
}

function CombineForm({
  isReadOnly,
  saved,
  draft,
  onChoose,
  preview,
  failed,
  saving,
  onSave,
  updatedBy,
  updatedAt,
}: {
  isReadOnly: boolean;
  saved: CombineMode;
  draft: CombineMode;
  onChoose: (m: CombineMode) => void;
  preview: ReactNode;
  failed: boolean;
  saving: boolean;
  onSave: () => void;
  updatedBy?: string;
  updatedAt?: string;
}) {
  return (
    <div className="space-y-4">
      <fieldset className="space-y-3" disabled={isReadOnly}>
        <legend className="sr-only">When someone's roles grant more than one persona</legend>
        {MODES.map((m) => (
          <label key={m.value} className="flex items-start gap-2 text-sm">
            <input
              type="radio"
              name="personas-combine"
              className="mt-1"
              checked={draft === m.value}
              onChange={() => onChoose(m.value)}
            />
            <span>
              {m.label}
              {m.value === saved && <span className="ml-2 text-xs text-muted-foreground">Current</span>}
              <span className="block text-xs text-muted-foreground">{m.help}</span>
            </span>
          </label>
        ))}
      </fieldset>
      {preview}
      <p className="text-xs text-muted-foreground">
        Personas assigned in the platform are added to what a person's roles grant, whichever is chosen. A person
        holding an external persona gets that persona alone. The change is recorded in the activity log.
      </p>
      {failed && (
        <Alert variant="destructive" className="py-2">
          <AlertDescription>The setting could not be saved.</AlertDescription>
        </Alert>
      )}
      <div className="flex items-center justify-between gap-3">
        <UpdatedByMeta updatedBy={updatedBy} updatedAt={updatedAt} />
        {!isReadOnly && (
          <Button type="button" disabled={draft === saved || saving} onClick={onSave}>
            {target(saved, draft) === "all" ? "Switch to combine" : "Switch to highest priority"}
          </Button>
        )}
      </div>
    </div>
  );
}

/** target is the mode the switch button moves to: the one chosen, else the other. */
function target(saved: CombineMode, draft: CombineMode): CombineMode {
  if (draft !== saved) return draft;
  return saved === "all" ? "priority" : "all";
}

function Preview({
  mode,
  changes,
  loading,
}: {
  mode: CombineMode;
  changes?: CombineChange[];
  loading: boolean;
}) {
  if (loading || !changes) return <p className="text-sm text-muted-foreground">Working out who this changes...</p>;
  const verb = mode === "all" ? "combine" : "the highest priority persona";
  if (changes.length === 0) {
    return <p className="text-sm text-muted-foreground">Switching to {verb} changes no one's access.</p>;
  }
  const gaining = mode === "all";
  return (
    <div className="space-y-2">
      <Alert variant="warning" className="py-2">
        <AlertDescription>
          Switching to {verb} changes access for{" "}
          <strong>{changes.length === 1 ? "1 person" : `${changes.length} people`}</strong>, from the roles recorded at
          their last sign-in.
        </AlertDescription>
      </Alert>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Person</TableHead>
            <TableHead>Personas their roles grant</TableHead>
            <TableHead>{gaining ? "Would gain" : "Would lose"}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {changes.map((c) => (
            <TableRow key={c.email}>
              <TableCell>{c.name || c.email}</TableCell>
              <TableCell>{c.personas.join(", ")}</TableCell>
              <TableCell>{difference(c, gaining)}</TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  );
}

function difference(c: CombineChange, gaining: boolean): string {
  const conns = gaining ? c.gains_connections : c.loses_connections;
  const tools = gaining ? c.gains_tools : c.loses_tools;
  const parts = [...conns];
  if (tools > 0) parts.push(tools === 1 ? "1 tool" : `${tools} tools`);
  return parts.join(", ") || "Nothing";
}
