import {
  SCRIPT_NAME_RE,
  useRenameScript,
  useScriptRenamePreview,
  type ScriptRenameLoader,
  type ScriptRenamePreview,
} from "@/api/portal/hooks/scriptRename";
import type { ScriptContract } from "@/api/portal/hooks/scripts";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { failureText, useRenameForm } from "@/lib/useRenameForm";
import { NameField } from "@/components/patterns/NameField";

// ScriptRenameDialog renames an automation (#2875). The platform says what the
// rename keeps and what it changes before anything changes, and refuses a name
// another automation holds and a library a version that can still run loads,
// naming each of those versions.

interface Props {
  scriptId: string;
  contract: ScriptContract;
  onClose: () => void;
}

const NAME_RULE = "A name uses lowercase letters, digits, hyphens and underscores, starts with a letter or digit, and is at most 128 characters.";

export function ScriptRenameDialog({ scriptId, contract, onClose }: Props) {
  const form = useRenameForm((name) => (SCRIPT_NAME_RE.test(name) ? "" : NAME_RULE));
  const { ready, problem } = form.answer(useScriptRenamePreview(scriptId, form.asked).data);
  const rename = useRenameScript(scriptId);
  const loaders = ready?.loaders ?? [];
  const refusedForLoaders = loaders.length > 0;
  const submit = () => {
    form.setFailure(null);
    rename.mutate(form.clean, {
      onSuccess: onClose,
      onError: (e) => form.setFailure(failureText(e, "The automation could not be renamed")),
    });
  };
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>Rename {contract.name}</DialogTitle>
          <DialogDescription>{keptName(contract)}</DialogDescription>
        </DialogHeader>
        <div className="space-y-3">
          <NameField id="script-rename-to" value={form.name} onChange={form.setName} problem={refusedForLoaders ? "" : problem} />
          {refusedForLoaders && <LoadersRefusal problem={problem} loaders={loaders} />}
          {ready && !problem && <RenameEffects preview={ready} />}
          {form.failure && <p className="text-sm text-destructive">{form.failure}</p>}
        </div>
        <RenameFooter refused={refusedForLoaders} disabled={rename.isPending || !ready || problem !== ""} onClose={onClose} onRename={submit} />
      </DialogContent>
    </Dialog>
  );
}

/** keptName says the display name a rename leaves, or that the script is a library. */
function keptName(contract: ScriptContract): string {
  if (contract.library) return "A library.";
  return contract.display_name ? `The display name, ${contract.display_name}, stays as it is.` : "Its display name stays as it is.";
}

function RenameFooter({ refused, disabled, onClose, onRename }: { refused: boolean; disabled: boolean; onClose: () => void; onRename: () => void }) {
  return (
    <DialogFooter>
      <Button variant="outline" onClick={onClose}>
        {refused ? "Close" : "Cancel"}
      </Button>
      {!refused && (
        <Button onClick={onRename} disabled={disabled}>
          Rename
        </Button>
      )}
    </DialogFooter>
  );
}

/** whyText says why a loading version can still run. */
function whyText(l: ScriptRenameLoader): string {
  switch (l.why) {
    case "release":
      return l.application ? `pinned by a release of ${l.application}` : "pinned by a release";
    case "approved":
      return "the approved version";
    case "run":
      return "a queued or running run";
  }
  return "the latest saved version";
}

function LoadersRefusal({ problem, loaders }: { problem: string; loaders: ScriptRenameLoader[] }) {
  return (
    <div role="alert" className="space-y-2 rounded-md border border-destructive/40 bg-destructive/5 p-3" data-testid="script-rename-loaders">
      <p className="text-sm text-destructive">{problem}</p>
      <div className="overflow-x-auto">
        <table className="w-full text-xs">
          <thead>
            <tr className="text-left text-muted-foreground">
              <th className="py-1 pr-2 font-medium">Automation</th>
              <th className="py-1 pr-2 font-medium">Owner</th>
              <th className="py-1 font-medium">Version that loads it</th>
            </tr>
          </thead>
          <tbody>
            {loaders.map((l) => (
              <tr key={`${l.script_id}-${l.version}-${l.why}`} className="border-t">
                <td className="py-1 pr-2">{l.script}</td>
                <td className="py-1 pr-2">{l.owner}</td>
                <td className="py-1">
                  v{l.version}, {whyText(l)}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <p className="text-xs text-muted-foreground">
        Only versions that can still run count: the latest saved, one a release pins, an approved one, or one a queued or running run will
        execute.
      </p>
    </div>
  );
}

function RenameEffects({ preview: p }: { preview: ScriptRenamePreview }) {
  return (
    <div className="space-y-3" data-testid="script-rename-effects">
      <div>
        <p className="mb-1 text-sm font-semibold">What stays</p>
        <ul className="list-disc space-y-1 pl-4 text-xs">
          {p.stays.map((s) => (
            <li key={s}>{s}</li>
          ))}
        </ul>
      </div>
      <div className="rounded-md border border-amber-300 bg-amber-50 p-3 text-amber-950 dark:border-amber-700 dark:bg-amber-950/40 dark:text-amber-100">
        <p className="mb-1.5 text-sm font-semibold">What changes</p>
        <ul className="list-disc space-y-1 pl-4 text-xs">
          {p.changes.map((c) => (
            <li key={c}>{c}</li>
          ))}
        </ul>
      </div>
      <p className="text-xs text-muted-foreground">{p.unchanged.join(" ")}</p>
    </div>
  );
}
