import { useState } from "react";
import { useSiteBranches, useStartBranch, type Site, type SiteBranch, type SiteEnvironment } from "@/api/portal/hooks/sites";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { useTypedNameCheck } from "./siteNameCheck";
import { STATUS_LABEL, startedFrom, statusNote } from "./branchFormat";
import { Failure, SiteLink } from "./SiteParts";
import { bareAddress, day, errorText } from "./siteFormat";

// A site's page takes everything about branches from here.
export { BranchBanner } from "./SiteBranchBanner";
export { SiteBranchReleaseTab } from "./SiteBranchRelease";

const ROW = "grid grid-cols-1 gap-x-4 gap-y-1 @2xl:grid-cols-[minmax(0,1.6fr)_minmax(0,1fr)_minmax(0,1fr)_minmax(0,1fr)]";

// SiteBranchesTab is the sites started from this one (#2893): what each
// started from, who owns it, and whether it is open, was released into this
// site or was closed. At phone width a row is a card.
export function SiteBranchesTab({ site, onNavigate }: { site: Site; onNavigate: (path: string) => void }) {
  const { data, isLoading, error } = useSiteBranches(site.name);
  const branches = data?.branches ?? [];
  return (
    <SectionCard title="Branches">
      <div className="space-y-3">
        <p className="text-sm text-muted-foreground">
          A branch is edited the same way, here, in its own dev. When it is ready, release it into {site.name}.
        </p>
        {error ? (
          <Alert variant="destructive">
            <AlertDescription>{error.message}</AlertDescription>
          </Alert>
        ) : isLoading ? (
          <p className="text-sm text-muted-foreground">Loading…</p>
        ) : branches.length === 0 ? (
          <p className="text-sm text-muted-foreground">No branches yet.</p>
        ) : (
          <div className="@container" data-testid="branch-list">
            <div className={`${ROW} hidden border-b px-3 py-2 text-xs font-medium text-muted-foreground @2xl:grid`} aria-hidden>
              <div>Name</div>
              <div>Started from</div>
              <div>Owner</div>
              <div>Status</div>
            </div>
            {branches.map((b) => (
              <div key={b.name} className={`${ROW} border-b px-3 py-3 text-sm`} data-testid={`branch-${b.name}`}>
                <div className="min-w-0">
                  <SiteLink name={b.name} onNavigate={onNavigate} />
                  {b.description && <p className="break-words text-xs text-muted-foreground">{b.description}</p>}
                </div>
                <div>
                  <span className="text-muted-foreground @2xl:hidden">Started from </span>
                  {startedFrom(b)}
                  <p className="text-xs text-muted-foreground">{day(b.created_at)}</p>
                </div>
                <div className="break-all">{b.owner_email}</div>
                <div className="flex flex-wrap items-center gap-2">
                  <Badge variant={STATUS_LABEL[b.status].variant}>{STATUS_LABEL[b.status].label}</Badge>
                  <span className="text-xs text-muted-foreground">{statusNote(b)}</span>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>
    </SectionCard>
  );
}

type From = SiteBranch["started_from"];

interface StartChoice {
  from: From;
  label: string;
  about: string;
}

/** startChoices is what a branch of the site can start from; an environment serving nothing is left out. */
function startChoices(site: Site): StartChoice[] {
  const served = (name: string) => site.environments.find((e: SiteEnvironment) => e.name === name)?.release ?? 0;
  const prod = served("prod");
  const dev = served("dev");
  const out: StartChoice[] = [];
  const at = bareAddress(site.addresses.prod ?? "");
  if (prod) out.push({ from: "prod", label: `prod, release ${prod}`, about: at ? `What people see at ${at} now` : "What people see now" });
  if (dev) out.push({ from: "dev", label: `dev, release ${dev}`, about: "With changes made and checked in dev, not yet promoted" });
  out.push({ from: "empty", label: "Empty", about: "No files" });
  return out;
}

// NewBranchDialog starts a branch: its name, and which of the site's files it
// starts with.
export function NewBranchDialog({ site, onClose, onNavigate }: { site: Site; onClose: () => void; onNavigate: (path: string) => void }) {
  const start = useStartBranch(site.name);
  const choices = startChoices(site);
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [from, setFrom] = useState<From>(choices[0]!.from);
  const [made, setMade] = useState<{ name: string; left: string[] } | null>(null);
  const [failure, setFailure] = useState<string | null>(null);
  const typed = name.trim();
  const answer = useTypedNameCheck(typed);
  const refusal = answer?.refusal ?? "";
  const open = (branch: string) => {
    onClose();
    onNavigate(`/sites/${encodeURIComponent(branch)}`);
  };
  const submit = () => {
    setFailure(null);
    start.mutate(
      { name: typed, description: description.trim(), from },
      {
        onSuccess: (s) => (s.folders_left_out.length ? setMade({ name: s.name, left: s.folders_left_out }) : open(s.name)),
        onError: (e) => setFailure(errorText(e, "The branch could not be created")),
      },
    );
  };
  if (made) return <FoldersLeftOut {...made} onOpen={() => open(made.name)} />;
  return (
    <Dialog open onOpenChange={(o) => !o && !start.isPending && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>New branch of {site.name}</DialogTitle>
        </DialogHeader>
        <div className="space-y-4">
          <Alert>
            <AlertDescription>
              A branch is a separate copy of the site for a change that takes long enough for {site.name} to move on meanwhile, such as a redesign. For a smaller change, edit {site.name}&apos;s dev.
            </AlertDescription>
          </Alert>
          <NameField value={name} onChange={setName} refusal={refusal} preview={bareAddress(answer?.addresses.dev ?? "")} />
          <div className="space-y-1">
            <Label htmlFor="branch-description">Description</Label>
            <Textarea id="branch-description" value={description} onChange={(e) => setDescription(e.target.value)} />
          </div>
          <StartFrom choices={choices} value={from} onChange={setFrom} />
          <p className="text-xs text-muted-foreground">
            The new site is yours. People with access to {site.name} don&apos;t get access to it until you share it.
          </p>
          <Failure text={failure} />
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose} disabled={start.isPending}>
            Cancel
          </Button>
          <Button onClick={submit} disabled={!answer || refusal !== "" || start.isPending}>
            {start.isPending ? "Creating…" : "Create branch"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function NameField({ value, onChange, refusal, preview }: { value: string; onChange: (v: string) => void; refusal: string; preview: string }) {
  return (
    <div className="space-y-1">
      <Label htmlFor="branch-name">Name</Label>
      <Input id="branch-name" value={value} autoFocus aria-invalid={refusal ? true : undefined} aria-describedby="branch-name-note" onChange={(e) => onChange(e.target.value)} />
      <p id="branch-name-note" className={`break-all text-xs ${refusal ? "text-destructive" : "text-muted-foreground"}`}>
        {refusal || (preview && `Preview address ${preview}`)}
      </p>
    </div>
  );
}

function StartFrom({ choices, value, onChange }: { choices: StartChoice[]; value: From; onChange: (v: From) => void }) {
  return (
    <fieldset className="space-y-2">
      <legend className="text-sm font-medium">Start from</legend>
      {choices.map((c) => (
        <label key={c.from} className="flex cursor-pointer items-start gap-2 text-sm">
          <input type="radio" name="branch-from" className="mt-1" value={c.from} checked={value === c.from} onChange={() => onChange(c.from)} />
          <span>
            {c.label}
            <span className="block text-xs text-muted-foreground">{c.about}</span>
          </span>
        </label>
      ))}
    </fieldset>
  );
}

/** FoldersLeftOut names the original's folders the new branch does not serve. */
function FoldersLeftOut({ name, left, onOpen }: { name: string; left: string[]; onOpen: () => void }) {
  return (
    <Dialog open onOpenChange={(o) => !o && onOpen()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{name} was created</DialogTitle>
        </DialogHeader>
        <p className="text-sm">You can&apos;t read these folders in Resources, so {name} doesn&apos;t serve them:</p>
        <ul className="list-disc pl-5 font-mono text-sm">
          {left.map((p) => (
            <li key={p}>{p}</li>
          ))}
        </ul>
        <DialogFooter>
          <Button onClick={onOpen}>Open {name}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
