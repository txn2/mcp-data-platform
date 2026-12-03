import { useState } from "react";
import { useDeleteView, useUpdateView, type SavedView, type ViewShare } from "@/api/portal/hooks/views";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { MSG_FAILED, MSG_NAME_REQUIRED } from "./ViewFormDialog";

/** Who a delete takes the view away from, as its confirmation says. */
export function deleteReach(shares: ViewShare[]): string {
  if (shares.length === 0) return "No asset changes.";
  const parts: string[] = [];
  if (shares.some((s) => s.everyone)) parts.push("everyone signed in");
  for (const s of shares) if (s.shared_with_persona) parts.push(`the ${s.shared_with_persona} persona`);
  const people = shares.filter((s) => !s.everyone && !s.shared_with_persona).length;
  if (people > 0) parts.push(`${people} ${people === 1 ? "person" : "people"}`);
  const list = parts.length > 1 ? `${parts.slice(0, -1).join(", ")} and ${parts[parts.length - 1]}` : parts[0];
  return `It disappears for ${list}. No asset changes.`;
}

/** DeleteViewDialog confirms deleting a view: the filters go, no asset changes. */
export function DeleteViewDialog({
  view,
  shares,
  onDeleted,
  onClose,
}: {
  view: SavedView;
  shares: ViewShare[];
  onDeleted: () => void;
  onClose: () => void;
}) {
  const del = useDeleteView();
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-[460px]">
        <DialogHeader>
          <DialogTitle>Delete &ldquo;{view.name}&rdquo;?</DialogTitle>
          <DialogDescription>{deleteReach(shares)}</DialogDescription>
        </DialogHeader>
        {del.isError && <p role="alert" className="text-sm text-destructive">The view could not be deleted. Try again.</p>}
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>Cancel</Button>
          <Button
            variant="destructive"
            disabled={del.isPending}
            onClick={() => del.mutate(view.id, { onSuccess: () => { onClose(); onDeleted(); } })}
          >
            Delete view
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/** RenameViewDialog changes a view's name and description. */
export function RenameViewDialog({ view, onClose }: { view: SavedView; onClose: () => void }) {
  const update = useUpdateView();
  const [name, setName] = useState(view.name);
  const [description, setDescription] = useState(view.description);
  const [error, setError] = useState<string | null>(null);
  const save = () => {
    if (!name.trim()) {
      setError(MSG_NAME_REQUIRED);
      return;
    }
    update.mutate(
      { id: view.id, name: name.trim(), description: description.trim() },
      { onSuccess: onClose, onError: () => setError(MSG_FAILED) },
    );
  };
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-[460px]">
        <DialogHeader>
          <DialogTitle>Rename view</DialogTitle>
          <DialogDescription>Everyone it is shared with sees the new name.</DialogDescription>
        </DialogHeader>
        <div className="space-y-3">
          <div className="space-y-1.5">
            <label htmlFor="rename-view-name" className="text-sm font-medium">Name</label>
            <Input id="rename-view-name" value={name} onChange={(e) => setName(e.target.value)} />
          </div>
          <div className="space-y-1.5">
            <label htmlFor="rename-view-description" className="text-sm font-medium">Description (optional)</label>
            <Textarea id="rename-view-description" rows={2} value={description} onChange={(e) => setDescription(e.target.value)} />
          </div>
          {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>Cancel</Button>
          <Button onClick={save} disabled={update.isPending}>Save</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
