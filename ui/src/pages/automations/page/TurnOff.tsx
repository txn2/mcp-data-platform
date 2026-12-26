import { useAutomationsChanged } from "@/api/automations/list";
import { switchAutomation, useWork } from "@/api/automations/one";
import { toastWithUndo } from "@/api/changes";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { whyNot } from "../words";
import type { One } from "./useOne";

/** Turns the whole automation on or off, with a way back. */
export function useSwitch(id: string) {
  const work = useWork();
  const after = useAutomationsChanged();
  return async (on: boolean) => {
    await work.mutateAsync(() => switchAutomation(id, on));
    toastWithUndo(`The automation is ${on ? "on" : "off"}`, () => switchAutomation(id, !on), after);
  };
}

export const sayStillOff = (err: unknown) => toast({ text: `The automation was not turned on. ${whyNot(err)}` });

/** Asked first, because everything that starts it stops doing so. */
export function TurnOff({ one: { id, row }, onClose }: { one: One; onClose: () => void }) {
  const turn = useSwitch(id);
  const n = row.schedules.length + row.starts.filter((s) => s.type !== "schedule").length;
  const guards = row.starts.some((s) => s.type === "policy" || s.type === "transform");
  const yes = async () => {
    const refused = await turn(false).then(() => null, (err: unknown) => err);
    if (refused) throw new Error(`The automation was not turned off. ${whyNot(refused)}`);
    onClose();
  };
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title="Turn off this automation?"
      description={
        <div className="grid gap-2">
          <p>{n > 0 && `${n === 1 ? "Its handlers do" : `Its ${plural(n, "handler")} do`} not start it. `}{row.form && "People cannot send the form. "}No one can run it manually.</p>
          {guards && <p>Its policies and transforms still work on calls. Turn them off in Handlers to stop them.</p>}
          {row.state === "running" && <p>The current run continues until it ends.</p>}
          <p>You can turn it on again at any time.</p>
        </div>
      }
      confirmLabel="Turn off"
      busyLabel="Turning off…"
      onConfirm={yes}
    />
  );
}
