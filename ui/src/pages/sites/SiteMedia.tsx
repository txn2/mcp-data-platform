import { useState } from "react";
import { Folder, Plus } from "lucide-react";
import { answersAnyone, folderBody, useUpdateSite, type Site, type SiteMedia } from "@/api/portal/hooks/sites";
import { useProjects } from "@/api/portal/hooks/projects";
import { useFacets } from "@/api/resources/hooks";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { useAuthStore } from "@/stores/auth";
import { PagesFromContent } from "./SiteContent";
import { Failure } from "./SiteParts";
import { folderReaders, libraryLabel } from "./siteFolders";
import { errorText, orderedEnvironments } from "./siteFormat";

// The Content tab (#2591, #2955): the Resources folders a site serves outside
// its releases, the files of one served as they are, the records of another
// made into pages by the site's templates. Publish, promote and roll back leave
// them alone. Adding a folder publishes what is in it, so the person adding one
// must be able to read it; the server checks, and refuses one they cannot.

export function SiteMediaTab({ site }: { site: Site }) {
  const media = site.media ?? [];
  const [dialog, setDialog] = useState<{ change?: SiteMedia } | null>(null);
  return (
    <>
      <SectionCard
        title="Folders"
        action={
          media.length > 0 && (
            <Button size="sm" onClick={() => setDialog({})}>
              <Plus className="h-4 w-4" aria-hidden />
              Add folder
            </Button>
          )
        }
      >
        <div className="space-y-3">
          <p className="text-sm text-muted-foreground">Files from Resources, served on this site with no release.</p>
          {media.length > 0 && <PublicNotice site={site} media={media} />}
          {media.length === 0 ? (
            <div className="rounded border border-dashed p-6 text-center" data-testid="media-empty">
              <p className="font-medium">No folders yet</p>
              <p className="text-xs text-muted-foreground">Keep images, downloads, and the records pages are made from in Resources. A change there shows on the site at once.</p>
              <Button size="sm" className="mt-3" onClick={() => setDialog({})}>
                Add folder
              </Button>
            </div>
          ) : (
            <FolderTable site={site} media={media} onChange={(change) => setDialog({ change })} />
          )}
        </div>
      </SectionCard>
      <PagesFromContent site={site} />
      {dialog && <FolderDialog site={site} change={dialog.change} onClose={() => setDialog(null)} />}
    </>
  );
}

function PublicNotice({ site, media }: { site: Site; media: SiteMedia[] }) {
  const pub = orderedEnvironments(site.environments).filter(answersAnyone);
  if (pub.length === 0) return null;
  const where = pub.flatMap((e) => e.public_domains.flatMap((h) => media.map((m) => `${h}${m.prefix}`)));
  return (
    <Alert variant="warning" data-testid="media-public">
      <AlertTitle>
        {pub.map((e) => e.name).join(", ")} {pub.length === 1 ? "has a public domain" : "have public domains"}
      </AlertTitle>
      <AlertDescription>
        Everything in these folders opens for anyone at {where.join(" and ")}. Every other address asks for a sign-in.
      </AlertDescription>
    </Alert>
  );
}

/** The environments with a folder of their own at a prefix, as "dev: Newsroom/drafts". */
function ownFolders(site: Site, prefix: string): string {
  return orderedEnvironments(site.environments)
    .flatMap((e) => (e.media ?? []).filter((m) => m.prefix === prefix).map((m) => `${e.name}: ${m.folder}`))
    .join(", ");
}

function FolderTable({ site, media, onChange }: { site: Site; media: SiteMedia[]; onChange: (m: SiteMedia) => void }) {
  const projects = useProjects("any").data?.projects;
  return (
    <div className="overflow-x-auto" data-testid="media-table">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Address</TableHead>
            <TableHead>Used for</TableHead>
            <TableHead>Folder</TableHead>
            <TableHead>Environments with their own</TableHead>
            <TableHead />
          </TableRow>
        </TableHeader>
        <TableBody>
          {media.map((m) => (
            <TableRow key={m.prefix}>
              <TableCell className="font-mono text-sm">{m.prefix}</TableCell>
              <TableCell>{m.content ? <Badge variant="info">Pages</Badge> : <Badge variant="muted">Files</Badge>}</TableCell>
              <TableCell className="whitespace-normal break-all">{libraryLabel(m, projects)}</TableCell>
              <TableCell className="whitespace-normal break-all">{ownFolders(site, m.prefix) || "None"}</TableCell>
              <TableCell className="text-right">
                <Button size="sm" variant="outline" aria-label={`Change ${m.prefix}`} onClick={() => onChange(m)}>
                  Change
                </Button>
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  );
}

/** Where a folder starts in the dialog: the one being changed, or a new one. */
function startOf(change: SiteMedia | undefined) {
  if (!change) return { prefix: "/media/", scope: "global" as const, scopeID: "", folder: "", pages: false };
  return { prefix: change.prefix, scope: change.scope, scopeID: change.scope_id ?? "", folder: change.folder, pages: change.content ?? false };
}

// FolderDialog adds a folder to a site, or changes or removes one it serves.
function FolderDialog({ site, change, onClose }: { site: Site; change?: SiteMedia; onClose: () => void }) {
  const update = useUpdateSite(site.name);
  const userId = useAuthStore((s) => s.user?.user_id ?? "");
  const [f, setF] = useState(() => startOf(change));
  const [failure, setFailure] = useState<string | null>(null);
  const others = (site.media ?? []).filter((m) => m !== change).map(folderBody);
  const save = (media: typeof others) => {
    setFailure(null);
    update.mutate({ media }, { onSuccess: onClose, onError: (e) => setFailure(errorText(e, "The folder could not be saved")) });
  };
  const submit = () =>
    save([...others, { prefix: f.prefix.trim(), scope: f.scope, scope_id: f.scopeID, folder: f.folder.trim().replace(/^\/+|\/+$/g, ""), content: f.pages }]);
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-[620px]">
        <DialogHeader>
          <DialogTitle>{change ? `Change ${change.prefix}` : `Add a folder to ${site.name}`}</DialogTitle>
          <DialogDescription>Served on every environment of {site.name}, unless an environment has its own folder there</DialogDescription>
        </DialogHeader>
        <div className="min-w-0 space-y-3">
          <div className="space-y-1">
            <Label htmlFor="media-prefix">Address</Label>
            <Input id="media-prefix" className="font-mono" value={f.prefix} disabled={!!change} onChange={(e) => setF({ ...f, prefix: e.target.value })} />
          </div>
          <FolderPick id="media" value={f} userId={userId} onChange={(v) => setF({ ...f, ...v })} />
          <UsedFor pages={f.pages} onPages={(pages) => setF({ ...f, pages })} />
          <WhoOpens site={site} />
          <GoesPublic site={site} />
          <Failure text={failure} testId="media-refused" />
        </div>
        <DialogFooter>
          {change && (
            <Button variant="outline" className="sm:mr-auto" disabled={update.isPending} onClick={() => save(others)}>
              Remove from site
            </Button>
          )}
          <Button variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button onClick={submit} disabled={!f.folder.trim() || !f.prefix.trim() || update.isPending}>
            {change ? "Save" : "Add"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function UsedFor({ pages, onPages }: { pages: boolean; onPages: (p: boolean) => void }) {
  const choices: [boolean, string, string][] = [
    [true, "Pages", "The site's templates turn each record into a page. Anyone who can write to this folder can publish to this site."],
    [false, "Files", "Images, downloads and data, served as they are."],
  ];
  return (
    <fieldset className="space-y-2">
      <legend className="text-sm font-medium">Used for</legend>
      {choices.map(([value, label, text]) => (
        <label key={label} className="flex items-start gap-2 rounded-md border p-2">
          <input type="radio" name="used-for" className="mt-1" checked={pages === value} onChange={() => onPages(value)} />
          <span>
            <span className="block font-medium">{label}</span>
            <span className="block text-xs text-muted-foreground">{text}</span>
          </span>
        </label>
      ))}
    </fieldset>
  );
}

// WhoOpens says who can open the folder's files on each environment (#3567):
// the site's readers may not be the people who open the folder in Resources.
function WhoOpens({ site }: { site: Site }) {
  return (
    <div className="space-y-1" data-testid="media-opens">
      <p className="text-sm font-medium">Who can open these files</p>
      <ul className="space-y-1 text-xs text-muted-foreground">
        {folderReaders(orderedEnvironments(site.environments)).map((g) => (
          <li key={g.readers} className="break-words">
            <span className="font-medium text-foreground">{g.environments.join(", ")}:</span> {g.readers}
          </li>
        ))}
      </ul>
    </div>
  );
}

function GoesPublic({ site }: { site: Site }) {
  const pub = site.environments.filter(answersAnyone).map((e) => e.name);
  if (pub.length === 0) return null;
  return (
    <Alert variant="warning" data-testid="media-goes-public">
      <AlertTitle>This folder becomes public at the public domains of {pub.join(", ")}</AlertTitle>
      <AlertDescription>Anyone can open what is in it there, and whatever is added to it later.</AlertDescription>
    </Alert>
  );
}

export interface FolderValue {
  scope: SiteMedia["scope"];
  scopeID: string;
  folder: string;
}

// FolderPick names a folder of Resources: a library, and one of the folders in
// it the person can read, from the same facets the Resources page draws its
// tree from; a typed path is checked by the server when it is saved.
export function FolderPick({ id, value, userId, onChange }: { id: string; value: FolderValue; userId: string; onChange: (v: FolderValue) => void }) {
  const facets = useFacets(value.scope === "global" ? { scope: "global" } : { scope: value.scope, scope_id: value.scopeID });
  const folders = (facets.data?.folders ?? []).filter((f) => f.path);
  return (
    <>
      <LibraryPick id={id} value={value} userId={userId} onChange={onChange} />
      <div className="space-y-1">
        <Label htmlFor={`${id}-folder`}>Folder</Label>
        <Input id={`${id}-folder`} className="font-mono" placeholder="Newsroom/live" value={value.folder} onChange={(e) => onChange({ ...value, folder: e.target.value })} />
        {folders.length > 0 && (
          <ul className="max-h-48 overflow-auto rounded border text-sm" data-testid={`${id}-folders`}>
            {folders.map((f) => (
              <li key={f.path}>
                <button
                  type="button"
                  className={`flex w-full items-center justify-between gap-2 px-3 py-1.5 text-left hover:bg-muted ${value.folder === f.path ? "bg-primary/10" : ""}`}
                  onClick={() => onChange({ ...value, folder: f.path })}
                >
                  <span className="flex min-w-0 items-center gap-2 font-mono">
                    <Folder className="h-3.5 w-3.5 shrink-0 text-muted-foreground" aria-hidden />
                    <span className="break-all">{f.path}</span>
                  </span>
                  <span className="shrink-0 text-xs text-muted-foreground">
                    {f.count.toLocaleString()} {f.count === 1 ? "file" : "files"}
                  </span>
                </button>
              </li>
            ))}
          </ul>
        )}
      </div>
    </>
  );
}

const PROJECT = "project:";

/** The library of a folder no option below names: a persona's, another person's, or a project the person is not on; "" for one that has an option. */
function keptLibrary(v: FolderValue, userId: string, projects: { id: string }[]): string {
  if (v.scope === "persona") return `Persona: ${v.scopeID}`;
  if (v.scope === "user" && v.scopeID !== userId) return "Another person's Resources";
  if (v.scope === "project" && !projects.some((p) => p.id === v.scopeID)) return "Another project";
  return "";
}

/** The library an option stands for, with no folder chosen yet. */
function libraryOf(option: string, userId: string): FolderValue {
  if (option.startsWith(PROJECT)) return { scope: "project", scopeID: option.slice(PROJECT.length), folder: "" };
  return option === "user" ? { scope: "user", scopeID: userId, folder: "" } : { scope: "global", scopeID: "", folder: "" };
}

// LibraryPick is the library a folder is in: Global, the person's own, or the
// Resources folder of a project they are on (#3567).
function LibraryPick({ id, value, userId, onChange }: { id: string; value: FolderValue; userId: string; onChange: (v: FolderValue) => void }) {
  const projects = useProjects().data?.projects ?? [];
  const kept = keptLibrary(value, userId, projects);
  const option = value.scope === "project" ? PROJECT + value.scopeID : value.scope;
  return (
    <div className="space-y-1">
      <Label htmlFor={`${id}-library`}>Library</Label>
      <select
        id={`${id}-library`}
        className="h-9 w-full rounded-md border bg-background px-3 text-sm"
        value={kept ? "kept" : option}
        onChange={(e) => e.target.value !== "kept" && onChange(libraryOf(e.target.value, userId))}
      >
        {kept && <option value="kept">{kept}</option>}
        <option value="global">Global</option>
        <option value="user">My Resources</option>
        {projects.length > 0 && (
          <optgroup label="Projects">
            {projects.map((p) => (
              <option key={p.id} value={PROJECT + p.id}>
                {p.name}
              </option>
            ))}
          </optgroup>
        )}
      </select>
    </div>
  );
}
