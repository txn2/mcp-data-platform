import {
  applicationNameProblem,
  useApplicationRenamePreview,
  useRenameApplication,
  type Application,
} from "@/api/portal/hooks/applications";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { NameField } from "@/components/patterns/NameField";
import { failureText, useRenameForm } from "@/lib/useRenameForm";

// RenameApplicationDialog renames an application (#2875). Before anything
// changes it shows the server's own account of what moves with the name: the
// application's address before and after, and one sentence per thing a rename
// changes for the people and systems that use it. The sentences are written by
// the platform, so this dialog, the tool's answer and the question an agent's
// rename puts to a person say the same.

interface Props {
  application: Application;
  onClose: () => void;
  /** onRenamed is told once the rename is made, with the application's id. */
  onRenamed?: (id: string) => void;
}

/** bare is an address without its scheme. */
function bare(address?: string): string {
  return (address ?? "").replace(/^https?:\/\//, "");
}

export function RenameApplicationDialog({ application: a, onClose, onRenamed }: Props) {
  const form = useRenameForm(applicationNameProblem);
  const { ready, problem } = form.answer(useApplicationRenamePreview(a.id, form.asked).data);
  const rename = useRenameApplication(a.id);
  const submit = () => {
    form.setFailure(null);
    rename.mutate(form.clean, {
      onSuccess: () => {
        onRenamed?.(a.id);
        onClose();
      },
      onError: (e) => form.setFailure(failureText(e, "The application could not be renamed")),
    });
  };
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>Rename {a.name}</DialogTitle>
          <DialogDescription>
            It keeps its id, parts, releases, environments, variables, schemas and data. No release is made or promoted.
          </DialogDescription>
        </DialogHeader>
        <div className="space-y-3">
          <NameField id="application-rename-to" value={form.name} onChange={form.setName} problem={problem} />
          {ready && !problem && <RenameEffects preview={ready} />}
          {form.failure && <p className="text-sm text-destructive">{form.failure}</p>}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button onClick={submit} disabled={rename.isPending || !ready || problem !== ""}>
            Rename
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function RenameEffects({ preview: p }: { preview: NonNullable<ReturnType<typeof useApplicationRenamePreview>["data"]> }) {
  return (
    <div className="space-y-3" data-testid="application-rename-effects">
      {p.address_now && (
        <div className="space-y-1 text-xs">
          <p>
            <span className="text-muted-foreground">Now </span>
            <span className="break-all font-mono">{bare(p.address_now)}</span>
          </p>
          <p>
            <span className="text-muted-foreground">After </span>
            <span className="break-all font-mono">{bare(p.address_after)}</span>
          </p>
        </div>
      )}
      {p.changes.length > 0 && (
        <div className="rounded-md border border-amber-300 bg-amber-50 p-3 text-amber-950 dark:border-amber-700 dark:bg-amber-950/40 dark:text-amber-100">
          <p className="mb-1.5 text-sm font-semibold">What changes</p>
          <ul className="list-disc space-y-1.5 pl-4 text-xs">
            {p.changes.map((c) => (
              <li key={c}>{c}</li>
            ))}
          </ul>
        </div>
      )}
      <p className="text-xs text-muted-foreground">{p.unchanged.join(" ")}</p>
    </div>
  );
}
