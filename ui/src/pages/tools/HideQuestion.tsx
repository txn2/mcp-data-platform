import type { ToolRow } from "@/api/admin/hooks/tools";
import { useShowing } from "@/api/admin/hooks/tools";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { plural, sayCount } from "@/lib/values";
import { titleOf } from "./words";

function Used({ calls, them }: { calls: number; them: string }) {
  if (calls === 0) return <>Nobody called {them} in the last 24 hours. </>;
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
      confirmLabel={one ? "Hide it" : `Hide ${sayCount(tools.length)}`}
      busyLabel="Hiding…"
      cancelLabel="Do not hide"
      onConfirm={hide}
      description={
        <div className="grid gap-2.5">
          <p>{counted && <Used calls={tools.reduce((n, t) => n + t.calls, 0)} them={them} />}From now on no assistant is told that {one ? "this tool exists" : "these tools exist"}.</p>
          <p><b>Hiding does not block {them}.</b> An assistant or automation that knows the name can still use {them}, if the persona allows it. To block a tool, change the personas.</p>
        </div>
      }
    />
  );
}
