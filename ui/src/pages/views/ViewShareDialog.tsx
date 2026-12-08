import { useMemo, useState } from "react";
import { X } from "lucide-react";
import { useSharePersonas } from "@/api/portal/hooks/assets";
import {
  useRevokeViewShare,
  useShareView,
  useViewShares,
  type SavedView,
  type ViewShare,
  type ViewShareRequest,
} from "@/api/portal/hooks/views";
import { RecipientSearch, type Recipient } from "@/components/share/RecipientSearch";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { audienceOf } from "./viewText";

// ViewShareDialog shares a view's definition (#2505) with a person, a persona
// or everyone signed in, as viewer or editor, and revokes a share. It says
// plainly what sharing does and does not do: the filters are readable by
// everyone it reaches, and no asset is opened to anyone by it.

type Level = "viewer" | "editor";

function requestOf(r: Recipient, permission: Level): ViewShareRequest {
  if (r.kind === "group") return { shared_with_persona: r.persona, permission };
  return { shared_with_email: r.email, permission };
}

function keyOf(s: ViewShare): string {
  if (s.shared_with_persona) return `g:${s.shared_with_persona}`;
  return `p:${(s.shared_with_email ?? "").toLowerCase()}`;
}

export function ViewShareDialog({ view, onClose }: { view: SavedView; onClose: () => void }) {
  const shares = useViewShares(view.id);
  const personas = useSharePersonas();
  const share = useShareView();
  const revoke = useRevokeViewShare();
  const [picked, setPicked] = useState<Recipient[]>([]);
  const [level, setLevel] = useState<Level>("viewer");
  const [failure, setFailure] = useState<string | null>(null);
  const list = shares.data ?? [];
  const everyone = list.find((s) => s.everyone);
  const audiences = list.filter((s) => !s.everyone);
  // Everyone signed in leaves external personas out, so they are not offered
  // as a group here either.
  const internalPersonas = useMemo(() => (personas.data?.personas ?? []).filter((p) => !p.external), [personas.data]);
  const has = useMemo(() => new Map(audiences.map((a) => [keyOf(a), "viewer" as const])), [audiences]);
  const pickedKeys = useMemo(() => new Set(picked.map((r) => r.key)), [picked]);

  async function run(body: ViewShareRequest) {
    setFailure(null);
    try {
      await share.mutateAsync({ id: view.id, ...body });
    } catch {
      setFailure("This could not be shared. Try again.");
    }
  }

  async function submit() {
    for (const r of picked) await run(requestOf(r, level));
    setPicked([]);
  }

  async function setGeneral(on: boolean) {
    setFailure(null);
    if (on) await run({ everyone: true, permission: "viewer" });
    else if (everyone) await revoke.mutateAsync({ id: view.id, shareId: everyone.id }).catch(() => setFailure("The share could not be removed."));
  }

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-[560px]">
        <DialogHeader>
          <DialogTitle>Share &ldquo;{view.name}&rdquo;</DialogTitle>
          <DialogDescription>Add people or personas who can open this view.</DialogDescription>
        </DialogHeader>
        <div className="space-y-4">
          <div className="space-y-2">
            {picked.length > 0 && (
              <ul className="flex flex-wrap gap-1.5" aria-label="To share with">
                {picked.map((r) => (
                  <li key={r.key} className="inline-flex items-center gap-1 rounded-full bg-muted px-2 py-0.5 text-xs">
                    {r.name}
                    <button type="button" aria-label={`Remove ${r.name}`} onClick={() => setPicked((cur) => cur.filter((x) => x.key !== r.key))}>
                      <X className="size-3" />
                    </button>
                  </li>
                ))}
              </ul>
            )}
            <div className="flex flex-wrap items-start gap-2">
              <div className="min-w-0 flex-1">
                <RecipientSearch
                  personas={internalPersonas}
                  has={has}
                  picked={pickedKeys}
                  onPick={(r) => setPicked((cur) => [...cur, r])}
                  placeholder="Name, email or persona"
                />
              </div>
              <select
                aria-label="Permission"
                value={level}
                onChange={(e) => setLevel(e.target.value as Level)}
                className="h-9 rounded-md border bg-background px-2 text-sm"
              >
                <option value="viewer">Can view</option>
                <option value="editor">Can edit</option>
              </select>
              <Button onClick={() => void submit()} disabled={picked.length === 0 || share.isPending}>Share</Button>
            </div>
          </div>

          <div className="rounded-lg border bg-muted/40 px-3 py-2 text-sm" data-testid="view-share-notice">
            <p className="font-medium">What sharing a view does</p>
            <p className="text-muted-foreground">Everyone it is shared with can read its filters, including tags, authors and table names.</p>
            <p className="text-muted-foreground">
              It gives no access to any asset. Each person sees only the assets they can already open, so two people can see different results.
            </p>
          </div>

          <div className="space-y-1">
            <p className="text-sm font-medium">People with access</p>
            <ul className="divide-y rounded-lg border" data-testid="view-share-list">
              <li className="flex items-center justify-between px-3 py-2 text-sm">
                <span>{view.owner_email}</span>
                <span className="text-muted-foreground">Owner</span>
              </li>
              {audiences.map((s) => (
                <li key={s.id} className="flex items-center justify-between gap-2 px-3 py-2 text-sm">
                  <span className="min-w-0 truncate">{audienceOf(s)}</span>
                  <span className="flex items-center gap-2">
                    <select
                      aria-label={`Permission for ${audienceOf(s)}`}
                      value={s.permission}
                      onChange={(e) =>
                        void run({
                          shared_with_email: s.shared_with_email,
                          shared_with_persona: s.shared_with_persona,
                          permission: e.target.value as Level,
                        })
                      }
                      className="h-8 rounded-md border bg-background px-1.5 text-xs"
                    >
                      <option value="viewer">Can view</option>
                      <option value="editor">Can edit</option>
                    </select>
                    <Button
                      variant="ghost"
                      size="sm"
                      aria-label={`Remove ${audienceOf(s)}`}
                      onClick={() => void revoke.mutateAsync({ id: view.id, shareId: s.id }).catch(() => setFailure("The share could not be removed."))}
                    >
                      Remove
                    </Button>
                  </span>
                </li>
              ))}
            </ul>
          </div>

          <div className="space-y-1">
            <p className="text-sm font-medium">General access</p>
            <select
              aria-label="General access"
              value={everyone ? "everyone" : "restricted"}
              onChange={(e) => void setGeneral(e.target.value === "everyone")}
              className="h-9 w-full rounded-md border bg-background px-2 text-sm"
            >
              <option value="restricted">Only people added</option>
              <option value="everyone">Everyone signed in</option>
            </select>
            <p className="text-xs text-muted-foreground">
              {everyone
                ? "Everyone signed in lists it under Shared with me for every person who signs in, as can view."
                : "There is no public link for a view."}
            </p>
          </div>
          {failure && <p role="alert" className="text-sm text-destructive">{failure}</p>}
        </div>
        <DialogFooter>
          <Button onClick={onClose}>Done</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
