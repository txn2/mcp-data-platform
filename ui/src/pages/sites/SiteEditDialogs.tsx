import { useState } from "react";
import { useDeleteSite, useSiteReleases, useUpdateSite, type Site } from "@/api/portal/hooks/sites";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { UserPicker } from "@/components/UserPicker";
import { bareAddress, errorText } from "./siteFormat";

// The dialogs that change or delete a site itself (#2559).

export function EditSiteDialog({ site, onClose }: { site: Site; onClose: () => void }) {
  const update = useUpdateSite(site.name);
  const [description, setDescription] = useState(site.description);
  const [owner, setOwner] = useState(site.owner_email);
  const [failure, setFailure] = useState<string | null>(null);
  const submit = () => {
    setFailure(null);
    update.mutate(
      {
        ...(description !== site.description ? { description } : {}),
        ...(owner.trim() !== site.owner_email ? { owner_email: owner.trim() } : {}),
      },
      { onSuccess: onClose, onError: (e) => setFailure(errorText(e, "The site could not be saved")) },
    );
  };
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Edit site</DialogTitle>
        </DialogHeader>
        <div className="space-y-3">
          <div className="space-y-1">
            <Label htmlFor="edit-name">Name</Label>
            <Input id="edit-name" value={site.name} disabled />
            <p className="text-xs text-muted-foreground">A site's name is part of its address, so it does not change.</p>
          </div>
          <div className="space-y-1">
            <Label htmlFor="edit-description">Description</Label>
            <Textarea id="edit-description" value={description} onChange={(e) => setDescription(e.target.value)} />
          </div>
          <div className="space-y-1">
            <Label>Owner</Label>
            <UserPicker value={owner} onChange={setOwner} />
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
          <Button onClick={submit} disabled={update.isPending}>
            Save
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export function DeleteSiteDialog({ site, onClose, onDeleted }: { site: Site; onClose: () => void; onDeleted: () => void }) {
  const remove = useDeleteSite(site.name);
  const releases = useSiteReleases(site.name);
  const [typed, setTyped] = useState("");
  const [failure, setFailure] = useState<string | null>(null);
  const addresses = [...new Set([...Object.values(site.pages_addresses ?? {}).filter(Boolean).map(bareAddress), ...site.domains.map((d) => d.hostname)])];
  const submit = () => {
    setFailure(null);
    remove.mutate(undefined, { onSuccess: onDeleted, onError: (e) => setFailure(errorText(e, "The site could not be deleted")) });
  };
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Delete {site.name}?</DialogTitle>
        </DialogHeader>
        <div className="space-y-3">
          <p className="text-sm">
            This takes the site offline and deletes all {releases.data?.releases.length ?? 0} releases. It cannot be undone.
          </p>
          <div>
            <p className="text-sm font-medium">These addresses stop working</p>
            {addresses.map((a) => (
              <p key={a} className="font-mono text-sm">
                {a}
              </p>
            ))}
          </div>
          <div className="space-y-1">
            <Label htmlFor="delete-confirm">Type {site.name} to confirm</Label>
            <Input id="delete-confirm" autoComplete="off" value={typed} onChange={(e) => setTyped(e.target.value)} />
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
          <Button variant="destructive" onClick={submit} disabled={typed !== site.name || remove.isPending}>
            Delete site
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
