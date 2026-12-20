import { useState } from "react";
import { Check } from "lucide-react";
import { useLinkCandidates, type Candidate } from "@/api/portal/hooks/linkCandidates";
import { useLinkItem, useProjectSecrets, type ProjectKind, type ProjectView } from "@/api/portal/hooks/projects";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { cn } from "@/lib/utils";
import { errorText } from "./projectFormat";

/** The chips a search is narrowed by, in the mockup's order. */
const CHIPS: { label: string; kind?: ProjectKind }[] = [
  { label: "All" },
  { label: "Sites", kind: "site" },
  { label: "Applications", kind: "application" },
  { label: "Automations", kind: "automation" },
  { label: "Assets", kind: "asset" },
  { label: "Collections", kind: "collection" },
  { label: "Resources", kind: "resource" },
  { label: "Knowledge", kind: "knowledge_page" },
  { label: "Prompts", kind: "prompt" },
  { label: "Connections", kind: "connection" },
  { label: "Tables", kind: "dataset" },
  { label: "Webhook sources", kind: "webhook_source" },
  { label: "Secrets", kind: "secret" },
];

/** chipsFor is the chips a person is offered: only an administrator links a webhook source (#2996) or a secret (#3158). */
export function chipsFor(admin: boolean): typeof CHIPS {
  return admin ? CHIPS : CHIPS.filter((c) => c.kind !== "webhook_source" && c.kind !== "secret");
}

const keyOf = (c: Pick<Candidate, "kind" | "id">) => `${c.kind}/${c.id}`;

/** useLinkedKeys is every item already on the project, as kind/id, and for an administrator every secret already among its own. */
function useLinkedKeys(view: Pick<ProjectView, "id" | "items" | "admin">): Set<string> {
  const secrets = useProjectSecrets(view.id, false, !!view.admin).data?.named ?? [];
  const out = new Set(secrets.map((s) => keyOf({ kind: "secret", id: s.name })));
  for (const [kind, items] of Object.entries(view.items)) for (const it of items ?? []) out.add(`${kind}/${it.id}`);
  return out;
}

// LinkItemDialog adds things that already exist to a project (#2988): one
// search across every kind, narrowed by chips, offering only what the person
// can open. Several are chosen and added at once; what is already in the
// project is marked and cannot be chosen again. No one types an id.
export function LinkItemDialog({ view, kind: initial, onClose }: { view: Pick<ProjectView, "id" | "name" | "items" | "admin">; kind?: ProjectKind; onClose: () => void }) {
  const link = useLinkItem(view.id);
  const [q, setQ] = useState("");
  const [kind, setKind] = useState<ProjectKind | undefined>(initial);
  const [chosen, setChosen] = useState<Map<string, Candidate>>(new Map());
  const [failure, setFailure] = useState<string | null>(null);
  const { data: found = [], isFetching } = useLinkCandidates(q, kind, !!view.admin);
  const linked = useLinkedKeys(view);

  const toggle = (c: Candidate) =>
    setChosen((prev) => {
      const next = new Map(prev);
      if (next.has(keyOf(c))) next.delete(keyOf(c));
      else next.set(keyOf(c), c);
      return next;
    });

  const add = async () => {
    setFailure(null);
    const failed: string[] = [];
    for (const c of chosen.values()) {
      try {
        await link.mutateAsync({ kind: c.kind, item: c.id });
      } catch (e) {
        failed.push(`${c.name}: ${errorText(e, "it could not be added")}`);
      }
    }
    if (failed.length === 0) onClose();
    else setFailure(failed.join(" "));
  };

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>Add to {view.name}</DialogTitle>
          <DialogDescription>Find anything you can open. Teammates see it only if they can open it too.</DialogDescription>
        </DialogHeader>
        <div className="space-y-3">
          <Input type="search" autoFocus aria-label="Search" placeholder="Search" value={q} onChange={(e) => setQ(e.target.value)} />
          <div role="group" aria-label="Kind" className="flex flex-wrap gap-1.5">
            {chipsFor(!!view.admin).map((c) => (
              <button
                key={c.label}
                type="button"
                aria-pressed={kind === c.kind}
                onClick={() => setKind(c.kind)}
                className={cn("rounded-full border px-2.5 py-0.5 text-xs", kind === c.kind ? "border-primary bg-primary/10 text-primary" : "text-muted-foreground hover:text-foreground")}
              >
                {c.label}
              </button>
            ))}
          </div>
          <ul aria-label="Results" className="max-h-80 divide-y overflow-auto rounded-lg border">
            {found.map((c) => {
              const already = linked.has(keyOf(c));
              const picked = chosen.has(keyOf(c));
              return (
                <li key={keyOf(c)}>
                  <button
                    type="button"
                    disabled={already}
                    aria-pressed={picked}
                    onClick={() => toggle(c)}
                    className={cn("flex w-full items-center gap-3 px-3 py-2 text-left", picked && "bg-accent", already ? "opacity-60" : "hover:bg-accent/60")}
                  >
                    <span className={cn("flex size-4 shrink-0 items-center justify-center rounded border", picked && "border-primary bg-primary text-primary-foreground")}>
                      {picked && <Check className="size-3" />}
                    </span>
                    <span className="min-w-0 flex-1">
                      <span className="block truncate text-sm">{c.name}</span>
                      <span className="block truncate text-xs text-muted-foreground">{c.detail}</span>
                    </span>
                    {already && <span className="text-xs text-muted-foreground">Already in this project</span>}
                  </button>
                </li>
              );
            })}
            {q.trim() && !isFetching && found.length === 0 && <li className="px-3 py-6 text-center text-sm text-muted-foreground">Nothing you can open matches.</li>}
            {!q.trim() && <li className="px-3 py-6 text-center text-sm text-muted-foreground">Type a name to search.</li>}
          </ul>
          {failure && (
            <Alert variant="destructive">
              <AlertDescription>{failure}</AlertDescription>
            </Alert>
          )}
        </div>
        <DialogFooter className="items-center">
          <span className="mr-auto text-sm text-muted-foreground">{chosen.size > 0 && `${chosen.size} chosen`}</span>
          <Button variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button onClick={add} disabled={chosen.size === 0 || link.isPending}>
            {chosen.size > 1 ? `Add ${chosen.size}` : "Add"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
