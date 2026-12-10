import { useMemo, useState } from "react";
import { Check } from "lucide-react";
import { useItemProjects, useLinkToProject, useProjects, useUnlinkItem, type ProjectKind } from "@/api/portal/hooks/projects";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { cn } from "@/lib/utils";
import { projectTree } from "./ProjectFilter";

/** Something a project can link, as a menu names it. */
export interface Linkable {
  id: string;
  name: string;
}

function message(e: unknown): string {
  return e instanceof Error && e.message ? e.message : "it could not be added";
}

// AddToProjectDialog puts one item, or several, in projects (#2990): search
// the projects the person is a Member or Lead of, choose several, and add.
// For one item the projects it is already in are marked, and Remove takes it
// out of one. The item keeps its own access: teammates who cannot open it do
// not see it.
export function AddToProjectDialog({ kind, items, onClose }: { kind: ProjectKind; items: Linkable[]; onClose: () => void }) {
  const [q, setQ] = useState("");
  const [chosen, setChosen] = useState<Set<string>>(new Set());
  const [failure, setFailure] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const data = useProjects("active").data;
  const single = items.length === 1 ? items[0]! : undefined;
  const already = new Set((useItemProjects(kind, single?.id ?? "").data?.projects ?? []).map((p) => p.id));
  const writable = useMemo(() => (data?.projects ?? []).filter((p) => p.role !== "viewer"), [data]);
  const tree = projectTree(writable).filter((p) => !q.trim() || p.name.toLowerCase().includes(q.trim().toLowerCase()));
  const link = useLinkToProject();

  const toggle = (id: string) =>
    setChosen((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });

  const add = async () => {
    setFailure(null);
    setBusy(true);
    const failed: string[] = [];
    for (const project of chosen) {
      for (const it of items) {
        try {
          await link.mutateAsync({ project, kind, item: it.id });
        } catch (e) {
          failed.push(`${it.name}: ${message(e)}`);
        }
      }
    }
    setBusy(false);
    if (failed.length === 0) onClose();
    else setFailure(failed.join(" "));
  };

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>Add to project</DialogTitle>
          <DialogDescription>{describe(items)} Teammates see it only if they can open it.</DialogDescription>
        </DialogHeader>
        <Input type="search" autoFocus aria-label="Find a project" placeholder="Find a project" value={q} onChange={(e) => setQ(e.target.value)} />
        <ProjectChoices tree={tree} already={already} chosen={chosen} onToggle={toggle} kind={kind} single={single} />
        {failure && (
          <Alert variant="destructive">
            <AlertDescription>{failure}</AlertDescription>
          </Alert>
        )}
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button onClick={add} disabled={chosen.size === 0 || busy}>
            {addLabel(chosen.size)}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function describe(items: Linkable[]): string {
  return items.length === 1 ? `${items[0]!.name} stays where it is and keeps its own access.` : `${items.length} items stay where they are and keep their own access.`;
}

function addLabel(n: number): string {
  return n > 1 ? `Add to ${n} projects` : "Add";
}

/** ProjectChoices is the projects to choose from, those the item is already in marked. */
function ProjectChoices({
  tree,
  already,
  chosen,
  onToggle,
  kind,
  single,
}: {
  tree: { id: string; name: string; depth: number }[];
  already: Set<string>;
  chosen: Set<string>;
  onToggle: (id: string) => void;
  kind: ProjectKind;
  single?: Linkable;
}) {
  return (
    <ul aria-label="Projects" className="max-h-72 divide-y overflow-auto rounded-lg border">
      {tree.map((p) => {
        const isIn = already.has(p.id);
        const marked = isIn || chosen.has(p.id);
        return (
          <li key={p.id} className="flex items-center gap-2 pr-2" style={{ paddingLeft: `${p.depth}rem` }}>
            <button
              type="button"
              disabled={isIn}
              aria-pressed={chosen.has(p.id)}
              onClick={() => onToggle(p.id)}
              className={cn("flex flex-1 items-center gap-2 px-3 py-2 text-left text-sm", chosen.has(p.id) && "bg-accent", isIn && "opacity-70")}
            >
              <span className={cn("flex size-4 items-center justify-center rounded border", marked && "border-primary bg-primary text-primary-foreground")}>{marked && <Check className="size-3" />}</span>
              {p.name}
              {isIn && <span className="ml-auto text-xs text-muted-foreground">Already in</span>}
            </button>
            {isIn && single && <RemoveFrom project={p.id} kind={kind} item={single.id} />}
          </li>
        );
      })}
      {tree.length === 0 && <li className="px-3 py-6 text-center text-sm text-muted-foreground">No project you can add to matches.</li>}
    </ul>
  );
}

function RemoveFrom({ project, kind, item }: { project: string; kind: ProjectKind; item: string }) {
  const unlink = useUnlinkItem(project);
  return (
    <Button variant="ghost" size="sm" disabled={unlink.isPending} onClick={() => unlink.mutate({ kind, item })}>
      Remove
    </Button>
  );
}
