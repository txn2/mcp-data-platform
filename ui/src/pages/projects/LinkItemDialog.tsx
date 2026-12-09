import { useState } from "react";
import { useLinkItem, type ProjectKind } from "@/api/portal/hooks/projects";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { KIND_ID_HINT, KIND_LABEL } from "./projectFormat";

const KINDS = Object.keys(KIND_LABEL) as ProjectKind[];

// LinkItemDialog links something that already exists to a project (#2892).
// The server links only what the caller can open; everyone else on the team
// sees it only when they can open it too.
export function LinkItemDialog({ project, kind: initial, onClose }: { project: string; kind?: ProjectKind; onClose: () => void }) {
  const link = useLinkItem(project);
  const [kind, setKind] = useState<ProjectKind>(initial ?? "asset");
  const [item, setItem] = useState("");
  const [failure, setFailure] = useState<string | null>(null);
  const submit = () => {
    setFailure(null);
    link.mutate({ kind, item: item.trim() }, { onSuccess: onClose, onError: (e) => setFailure(e instanceof Error ? e.message : "It could not be linked") });
  };
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>Link existing</DialogTitle>
          <DialogDescription>Teammates see a linked item only if they can already open it.</DialogDescription>
        </DialogHeader>
        <div className="space-y-3">
          <div className="space-y-1">
            <Label htmlFor="link-kind">Kind</Label>
            <select id="link-kind" className="h-9 w-full rounded-md border bg-background px-2 text-sm" value={kind} onChange={(e) => setKind(e.target.value as ProjectKind)}>
              {KINDS.map((k) => (
                <option key={k} value={k}>
                  {KIND_LABEL[k]}
                </option>
              ))}
            </select>
          </div>
          <div className="space-y-1">
            <Label htmlFor="link-item">{KIND_ID_HINT[kind]}</Label>
            <Input id="link-item" value={item} onChange={(e) => setItem(e.target.value)} />
          </div>
          {failure && (
            <Alert variant="destructive">
              <AlertDescription>{failure}</AlertDescription>
            </Alert>
          )}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button onClick={submit} disabled={!item.trim() || link.isPending}>
            Link
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
