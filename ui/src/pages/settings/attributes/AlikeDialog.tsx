import type { AlikeName } from "@/api/portal/hooks/attributeAdmin";
import { TYPE_LABEL } from "@/components/attributes/attributeFormat";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";

/** AlikeDialog asks whether a new name is one already in use (#3156), so one detail does not end up under two names. */
export function AlikeDialog({
  adding,
  names,
  saving,
  onUse,
  onCreate,
  onClose,
}: {
  adding: string;
  names: AlikeName[];
  saving: boolean;
  onUse: (name: AlikeName) => void;
  onCreate: () => void;
  onClose: () => void;
}) {
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>Is it one of these?</DialogTitle>
          <DialogDescription>You are adding “{adding}”.</DialogDescription>
        </DialogHeader>
        <ul className="max-h-[50vh] space-y-2 overflow-y-auto">
          {names.map((n) => (
            <li key={`${n.group}/${n.attribute ?? ""}/${n.option ?? ""}`} className="space-y-1.5 rounded-lg border p-3">
              <p className="text-sm font-semibold">{n.option ?? n.attribute ?? n.group}</p>
              <p className="text-xs text-muted-foreground">{about(n)}</p>
              <Button size="sm" variant="outline" onClick={() => onUse(n)}>
                Use this one
              </Button>
            </li>
          ))}
        </ul>
        <DialogFooter>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button disabled={saving} onClick={onCreate}>
            None of these: create it
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/** about is where a name is in use, what it holds and how widely. */
function about(n: AlikeName): string {
  const held = `${n.uses.toLocaleString()} ${n.uses === 1 ? "item" : "items"}`;
  if (n.option) return `${n.group} · ${n.attribute}`;
  return [n.attribute ? n.group : "Group", n.type && TYPE_LABEL[n.type], held].filter(Boolean).join(" · ");
}
