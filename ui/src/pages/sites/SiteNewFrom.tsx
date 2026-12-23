import { useState, type ReactNode } from "react";
import { useNewSiteFrom, useSiteCopyPlan, type CopiedFolders, type NotCopied, type Site, type SiteCopied, type SiteCopyPlan } from "@/api/portal/hooks/sites";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import { SiteNameField } from "./SiteNameField";
import { useTypedNameCheck } from "./siteNameCheck";
import { Failure } from "./SiteParts";
import { bareAddress, errorText } from "./siteFormat";

const count = (n: number, one: string) => `${n.toLocaleString("en-US")} ${one}${n === 1 ? "" : "s"}`;

/** foldersCopied is the folders a copy takes, a line each kind. */
function foldersCopied(f: CopiedFolders): string[] {
  const shared = [f.content ? count(f.content, "content folder") : "", f.media ? count(f.media, "media folder") : ""].filter(Boolean).join(" and ");
  const own = f.own ? `${count(f.own, "folder")} an environment serves in place of one` : "";
  return [shared, own].filter(Boolean);
}

const LEFT_BEHIND = ["Domains and the main address", "Who can open or manage it", "Applications and variables", "Releases, branches and history", "Environment settings, such as approval"];

function Lines({ title, lines }: { title: string; lines: string[] }) {
  return (
    <div>
      <p className="text-sm font-medium">{title}</p>
      <ul className="mt-1 list-disc space-y-0.5 pl-5 text-sm text-muted-foreground">
        {lines.map((l) => (
          <li key={l}>{l}</li>
        ))}
      </ul>
    </div>
  );
}

/** CopyFrom picks the environment a copy starts from, and says what the copy takes and leaves. */
function CopyFrom({ plan, from, onChange }: { plan: SiteCopyPlan; from: string; onChange: (v: string) => void }) {
  const source = plan.from.find((f) => f.environment === from);
  if (!source) return <p className="text-sm text-muted-foreground">There is nothing to copy yet: neither prod nor dev has a release.</p>;
  return (
    <>
      <div className="space-y-1">
        <Label htmlFor="copy-from">Copy from</Label>
        <Select value={from} onValueChange={onChange}>
          <SelectTrigger id="copy-from" className="w-full">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {plan.from.map((f) => (
              <SelectItem key={f.environment} value={f.environment}>
                {f.environment}, release {f.release}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <p className="text-xs text-muted-foreground">What this environment serves becomes release 1 in the new site&apos;s dev.</p>
      </div>
      <div className="grid gap-4 sm:grid-cols-2" data-testid="copy-plan">
        <Lines title="Copied" lines={[`${count(source.files, "file")} of release ${source.release}, which ${source.environment} serves`, ...foldersCopied(plan.folders)]} />
        <Lines title="Not copied" lines={LEFT_BEHIND} />
      </div>
    </>
  );
}

/** useNewSite is the dialog's form: what is typed and picked, and whether it can be sent. */
function useNewSite(site: string) {
  const plan = useSiteCopyPlan(site);
  const copy = useNewSiteFrom(site);
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [picked, setPicked] = useState("");
  const from = picked || plan.data?.from[0]?.environment || "";
  const typed = name.trim();
  const answer = useTypedNameCheck(typed);
  const usable = !!answer && !answer.refusal && from !== "";
  return { plan, copy, name, setName, description, setDescription, from, setFrom: setPicked, answer, usable, create: () => copy.mutate({ name: typed, description: description.trim(), from }) };
}

// NewSiteFromDialog makes a separate site from a copy of this one (#3256): its
// name, which environment's files it starts with, and what it does not take.
export function NewSiteFromDialog({ site, onClose, onNavigate }: { site: Site; onClose: () => void; onNavigate: (path: string) => void }) {
  const form = useNewSite(site.name);
  const { copy } = form;
  if (copy.data) return <Created made={copy.data} onClose={onClose} onNavigate={onNavigate} />;
  return (
    <Dialog open onOpenChange={(o) => !o && !copy.isPending && onClose()}>
      <DialogContent className="sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>New site from {site.name}</DialogTitle>
        </DialogHeader>
        <NewSiteFields form={form} />
        <DialogFooter>
          <Button variant="outline" onClick={onClose} disabled={copy.isPending}>
            Cancel
          </Button>
          <Button onClick={form.create} disabled={!form.usable || copy.isPending}>
            {copy.isPending ? "Creating…" : "Create site"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function NewSiteFields({ form }: { form: ReturnType<typeof useNewSite> }) {
  const { plan, answer } = form;
  return (
    <div className="space-y-4">
      <SiteNameField id="new-site-name" value={form.name} onChange={form.setName} refusal={answer?.refusal ?? ""} preview={bareAddress(answer?.addresses.dev ?? "")} />
      <div className="space-y-1">
        <Label htmlFor="new-site-description">Description</Label>
        <Textarea id="new-site-description" value={form.description} onChange={(e) => form.setDescription(e.target.value)} />
      </div>
      {plan.isLoading && <p className="text-sm text-muted-foreground">Loading…</p>}
      {plan.data && <CopyFrom plan={plan.data} from={form.from} onChange={form.setFrom} />}
      <p className="text-sm">The new site is private and yours. Later changes to either site do not reach the other.</p>
      <Failure text={failureOf(plan.error, form.copy.error)} />
    </div>
  );
}

function failureOf(plan: Error | null, copy: Error | null): string | null {
  if (copy) return errorText(copy, "The site could not be created");
  return plan ? errorText(plan, "What a copy takes could not be loaded") : null;
}

const LEFT_LABEL: Record<NotCopied["what"], string> = { domains: "Domains", access: "Shared with", applications: "Applications" };

/** Created says what the new site serves, and names what the original has that it does not. */
function Created({ made, onClose, onNavigate }: { made: SiteCopied; onClose: () => void; onNavigate: (path: string) => void }) {
  const folders = made.folders.content + made.folders.media;
  const row = (label: string, value: ReactNode) => (
    <div key={label} className="grid grid-cols-[7rem_minmax(0,1fr)] gap-2 px-3 py-2">
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="break-words">{value}</dd>
    </div>
  );
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{made.name} was created</DialogTitle>
        </DialogHeader>
        <div className="space-y-3 text-sm">
          <p>
            dev serves release {made.release}, with {count(made.files, "file")}
            {folders > 0 && ` and ${count(folders, "folder")}`} from {made.copied_from.site}. Nobody else can open it yet.
          </p>
          {made.not_copied.length > 0 && (
            <div>
              <p className="font-medium">Set these up on {made.name} if it needs them</p>
              <p className="text-xs text-muted-foreground">{made.copied_from.site} has:</p>
              <dl className="mt-1 divide-y rounded border" data-testid="not-copied">
                {made.not_copied.map((l) => row(LEFT_LABEL[l.what], l.names.join(", ")))}
              </dl>
            </div>
          )}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            Close
          </Button>
          <Button
            onClick={() => {
              onClose();
              onNavigate(`/sites/${encodeURIComponent(made.name)}`);
            }}
          >
            Open {made.name}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
