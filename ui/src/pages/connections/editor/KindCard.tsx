import * as React from "react";

import type { ConnectionKind } from "@/api/admin/hooks/connectionList";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Button } from "@/components/ui/button";
import { KINDS } from "../words";
import { KindIcon } from "./KindCards";
import { KIND_WORDS } from "./kindWords";

/** What is being connected, and the way back to the choice. */
export function KindCard({ kind, typed, onKind }: { kind: ConnectionKind; typed: string[]; onKind?: () => void }) {
  const [asked, setAsked] = React.useState(false);
  const change = () => (typed.length ? setAsked(true) : onKind?.());
  return (
    <section aria-label="Kind" className="flex items-center gap-2.5 rounded-lg border bg-card p-3">
      <KindIcon kind={kind} />
      <div className="min-w-0 flex-1">
        <b className="font-semibold">{KINDS[kind].label}</b>
        <p className="text-xs text-muted-foreground">{onKind ? KIND_WORDS[kind].about : "The kind and the name of a connection cannot be changed."}</p>
      </div>
      {onKind && <Button type="button" variant="outline" aria-label="Change the kind" onClick={change}>Change</Button>}
      {asked && (
        <ConfirmDialog
          open onOpenChange={(open) => !open && setAsked(false)} title="Choose another kind?" confirmLabel="Choose another kind" cancelLabel="Keep this kind"
          description={`What you typed under Settings is removed: ${typed.join(", ")}. The name and the description stay.`} onConfirm={onKind}
        />
      )}
    </section>
  );
}
