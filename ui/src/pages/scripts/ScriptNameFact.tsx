import { useState } from "react";
import type { ScriptContract } from "@/api/portal/hooks/scripts";
import { Button } from "@/components/ui/button";
import { ScriptRenameDialog } from "./ScriptRenameDialog";

// NameFact is the name manage_script and run_script take and lib: loads
// name, with Rename for the owner and an administrator (#2875). The title is
// the display name, which the Documentation card edits.
export function NameFact({ scriptId, contract, owned }: { scriptId: string; contract: ScriptContract; owned: boolean }) {
  const [renaming, setRenaming] = useState(false);
  return (
    <div className="min-w-0">
      <dt className="text-xs text-muted-foreground">Name</dt>
      <dd className="flex min-w-0 items-center gap-2">
        <span className="truncate font-mono" title={contract.name}>
          {contract.name}
        </span>
        {owned && (
          <Button type="button" variant="outline" size="xs" onClick={() => setRenaming(true)}>
            Rename
          </Button>
        )}
      </dd>
      {renaming && <ScriptRenameDialog scriptId={scriptId} contract={contract} onClose={() => setRenaming(false)} />}
    </div>
  );
}
