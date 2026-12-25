import { useState } from "react";

import { useVersion } from "@/api/automations/versions";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { sayCount } from "@/lib/values";
import type { One } from "../page/useOne";
import { usePeople } from "../parts/useYou";
import { toShown } from "../versions/versionLinks";
import { inText } from "../words";
import type { Code } from "./useCode";

/** Somebody else saved while the code was being changed: one of the two texts has to become the next version. */
export function Newer({ one, code, className }: { one: One; code: Code; className?: string }) {
  const { version } = one.full.contract;
  const by = useVersion(one.id, version).data?.saved_by;
  const nameOf = usePeople([by]);
  const who = by ? nameOf(by) : "Somebody";
  const [asks, setAsks] = useState(false);
  return (
    <Note tone="warn" className={className} title={`${who} saved version ${sayCount(version)} while you were editing`}>
      <p>Your changes are not saved. If you save now, your code becomes version {sayCount(version + 1)} and the changes by {who === "Somebody" ? "the other person" : inText(who)} are only in version {sayCount(version)}.</p>
      <div className="mt-2 flex flex-wrap gap-2">
        <Button type="button" variant="outline" onClick={() => one.go(toShown(one, { version, against: code.from }))}>Show what changed</Button>
        <Button type="button" variant="outline" onClick={code.saveMine}>Save mine as version {sayCount(version + 1)}</Button>
        <Button type="button" variant="outline" onClick={() => setAsks(true)}>Use the new version…</Button>
      </div>
      <ConfirmDialog
        open={asks}
        onOpenChange={setAsks}
        title={`Use version ${sayCount(version)}?`}
        description="Your unsaved changes are lost. This cannot be undone."
        confirmLabel="Use the new version"
        onConfirm={() => { code.drop(); code.close(); }}
      />
    </Note>
  );
}
