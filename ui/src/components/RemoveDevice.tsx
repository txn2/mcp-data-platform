import type { DesktopDevice } from "@/api/portal/hooks/desktop";
import { nameInTitle } from "@/lib/question";
import { toast } from "@/lib/toast";
import { ConfirmDialog } from "./ConfirmDialog";

/** Asks before a computer is signed out of the desktop app (#3720). */
export function RemoveDevice({ of, effect, onRemove, onClose, onDone }: {
  of: DesktopDevice;
  /** Who is signed out, and what they can do then. */
  effect: string;
  onRemove: () => Promise<unknown>;
  onClose: () => void;
  /** The line it was asked from is gone. */
  onDone?: () => void;
}) {
  const name = nameInTitle(of.name, "computer");
  const remove = () => onRemove().then(() => {
    onClose();
    toast({ text: `${name.replace(/^this/, "The")} was removed` });
    onDone?.();
  });
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => { if (!open) onClose(); }}
      title={`Remove ${name}?`}
      name={of.name}
      description={effect}
      confirmLabel="Remove computer"
      destructive
      onConfirm={remove}
    />
  );
}
