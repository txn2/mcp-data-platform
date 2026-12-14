import { useState } from "react";
import { useAddProjectPage, type ProjectPage } from "@/api/portal/hooks/projects";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { flatPages, pageTree } from "./pageTree";
import { errorText } from "./projectFormat";

// NewPageDialog adds a page to a project from its title (#2991), at the top
// level or under one of the project's pages (#3048).
export function NewPageDialog({ project, pages, onClose, onCreated }: { project: string; pages: ProjectPage[]; onClose: () => void; onCreated: (id: string) => void }) {
  const add = useAddProjectPage(project);
  const [title, setTitle] = useState("");
  const [under, setUnder] = useState("");
  const [failure, setFailure] = useState<string | null>(null);
  const ready = title.trim() !== "" && !add.isPending;
  const submit = () =>
    add.mutate(
      { title: title.trim(), body: "", ...(under && { parent_page_id: under }) },
      {
        onSuccess: (r) => {
          onClose();
          onCreated(r.id);
        },
        onError: (e) => setFailure(errorText(e, "The page could not be added")),
      },
    );
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>New page</DialogTitle>
          <DialogDescription>Only people who can open this project can read it. It opens in the editor once added.</DialogDescription>
        </DialogHeader>
        <div className="space-y-3">
          <div className="space-y-1">
            <Label htmlFor="page-title">Title</Label>
            <Input id="page-title" autoFocus value={title} onChange={(e) => setTitle(e.target.value)} onKeyDown={(e) => e.key === "Enter" && ready && submit()} />
          </div>
          <div className="space-y-1">
            <Label htmlFor="page-under">Under</Label>
            <select id="page-under" aria-describedby="page-under-help" className="h-9 w-full rounded-md border bg-background px-2 text-sm" value={under} onChange={(e) => setUnder(e.target.value)}>
              <option value="">No page</option>
              {flatPages(pageTree(pages)).map(({ page, depth }) => (
                <option key={page.id} value={page.id}>
                  {"  ".repeat(depth) + page.title}
                </option>
              ))}
            </select>
            <p id="page-under-help" className="text-xs text-muted-foreground">
              Leave it at &quot;No page&quot; to add it at the top level.
            </p>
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
          <Button onClick={submit} disabled={!ready}>
            Add page
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
