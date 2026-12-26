import type { ToolRow } from "@/api/admin/hooks/tools";
import { useShowing } from "@/api/admin/hooks/tools";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { plural, sayCount } from "@/lib/values";
import { titleOf } from "./words";

function Used({ calls, them }: { calls: number; them: string }) {
  if (calls === 0) return <>Not called in the last 24 hours. </>;
  return <>Assistants called {them} <b>{plural(calls, "time", "times")}</b> in the last 24 hours. </>;
}

/** Asks before tools are hidden from assistants, and says that this does not block them. */
export function HideQuestion({ tools, counted, onClose, onDone }: { tools: Pick<ToolRow, "name" | "title" | "calls">[]; counted: boolean; onClose: () => void; onDone?: () => void }) {
  const showing = useShowing();
  const one = tools.length === 1;
  const them = one ? "it" : "them";
  const hide = async () => {
    await showing.mutateAsync({ action: "hide", tools: tools.map((t) => ({ ...t, title: titleOf(t) })) });
    onDone?.();
    onClose();
  };
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => { if (!open) onClose(); }}
      title={`Hide ${one ? `“${titleOf(tools[0]!)}”` : plural(tools.length, "tool")} from assistants?`}
      confirmLabel={one ? "Hide" : `Hide ${sayCount(tools.length)}`}
      busyLabel="Hiding…"
      cancelLabel="Cancel"
      onConfirm={hide}
      description={
        <div className="grid gap-2.5">
          <p>{counted && <Used calls={tools.reduce((n, t) => n + t.calls, 0)} them={them} />}Assistants no longer see {one ? "this tool" : "these tools"}.</p>
          <p><b>Hiding does not block {them}.</b> Assistants and automations that know the name can still use {them} if their persona allows it. To block a tool, edit the personas.</p>
        </div>
      }
    />
  );
}
