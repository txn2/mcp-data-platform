import { useState } from "react";
import { Lock, UsersRound } from "lucide-react";
import { useGrantTeam, useSiteTeamGrants, type Site, type TeamGrant } from "@/api/portal/hooks/sites";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { TableCell, TableRow } from "@/components/ui/table";
import { Failure } from "./SiteParts";
import { day, errorText, orderedEnvironments } from "./siteFormat";

// A site's grants to a project's team (#2910): the rows on the Access tab,
// the dialog that makes one, and the words both use. A grant follows the
// team as it stands: the counts are today's, and a Lead decides from then on.

/** teamName is how a grant names its team; a project the reader cannot see is never named. */
export function teamName(g: TeamGrant): string {
  return g.project_name ? `Team of ${g.project_name}` : "A project's team";
}

const people = (n: number) => `${n} ${n === 1 ? "person" : "people"}`;

/** reach says whom a grant reaches today and what each can do. */
export function reach(g: TeamGrant): string {
  const personas = g.persona_count > 0 ? ` and ${g.persona_count} ${g.persona_count === 1 ? "persona" : "personas"}` : "";
  if (g.level === "view") return `Reaches ${people(g.people_count)}${personas} today, each can view`;
  return `Reaches ${people(g.people_count)}${personas} today: Leads and Members named by address manage, everyone else can view`;
}

/** accessLine is what a team grant gives, as the project's Sites section says it. */
export function accessLine(g: TeamGrant | undefined): string {
  if (!g) return "none for this team";
  if (g.level === "manage") return "this team can manage";
  return g.environments.length ? `this team can view ${g.environments.join(", ")}` : "this team can view every private environment";
}

/** TeamGrantRow is one team grant in a table of the Access tab. */
export function TeamGrantRow({ grant: g, envCell, canRemove, onRemove }: { grant: TeamGrant; envCell: boolean; canRemove: boolean; onRemove: () => void }) {
  const [open, setOpen] = useState(false);
  return (
    <TableRow>
      <TableCell>
        <div className="flex min-w-0 items-start gap-2">
          <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-muted" aria-hidden>
            <UsersRound className="h-4 w-4" />
          </span>
          <div className="min-w-0">
            <span className="break-all font-medium">{teamName(g)}</span>
            <div className="text-xs text-muted-foreground">{reach(g)}</div>
            {g.people.length + g.personas.length > 0 && (
              <button type="button" className="text-xs text-primary hover:underline" onClick={() => setOpen((o) => !o)}>
                {open ? "Hide the people" : "Show the people"}
              </button>
            )}
            {open && (
              <ul className="mt-1 space-y-0.5 text-xs" data-testid="team-people">
                {g.people.map((p) => (
                  <li key={`p:${p}`} className="break-all">
                    {p}
                  </li>
                ))}
                {g.personas.map((p) => (
                  <li key={`g:${p}`}>The {p} persona</li>
                ))}
              </ul>
            )}
          </div>
        </div>
      </TableCell>
      {envCell ? (
        <TableCell>
          {g.environments.length === 0 ? (
            <span className="text-xs text-muted-foreground">Every private environment</span>
          ) : (
            <div className="flex flex-wrap gap-1.5">
              {g.environments.map((e) => (
                <Badge key={e} variant="muted">
                  {e}
                </Badge>
              ))}
            </div>
          )}
        </TableCell>
      ) : (
        <TableCell>
          <Badge variant="muted">Can manage</Badge>
        </TableCell>
      )}
      <TableCell>
        <div>{day(g.created_at)}</div>
        <div className="text-xs text-muted-foreground">Added by {g.granted_by}</div>
      </TableCell>
      <TableCell>
        {canRemove && (
          <div className="flex justify-end">
            <Button size="sm" variant="outline" onClick={onRemove}>
              Remove
            </Button>
          </div>
        )}
      </TableCell>
    </TableRow>
  );
}

const NOT_OWNER = "Only the owner of the site or an administrator gives a team manage access. You can give the team view.";

/** existingNote is what a project's team already has on the site, for the project list. */
function existingNote(g: TeamGrant | undefined): string {
  if (!g) return "";
  if (g.level === "manage") return "already can manage";
  return g.environments.length ? `already has view on ${g.environments.join(", ")}` : "already has view";
}

// TeamGrantDialog gives a project's team access to a site. The list is the
// projects the site is linked to that the reader sees; manage is offered to
// the owner and administrators only, and the server refuses what this would
// not offer.
export function TeamGrantDialog({ site, project, onPeople, onClose }: { site: Site; project?: string; onPeople?: () => void; onClose: () => void }) {
  const f = useTeamGrantForm(site, project, onClose);
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-[560px]">
        <DialogHeader>
          <DialogTitle>Share {site.name} with a project's team</DialogTitle>
          <DialogDescription>Everyone on the team signs in with their platform account first</DialogDescription>
        </DialogHeader>
        {onPeople && <ShareKind team onPick={(team) => !team && onPeople()} />}
        {f.loaded && f.projects.length === 0 ? <NoProject site={site.name} /> : <TeamGrantForm site={site} f={f} />}
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button onClick={f.submit} disabled={!f.ready}>
            Share
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/** useTeamGrantForm is the project, level and environments a team grant is made with. */
function useTeamGrantForm(site: Site, project: string | undefined, onClose: () => void) {
  const { data } = useSiteTeamGrants(site.name);
  const grant = useGrantTeam(site.name);
  const projects = data?.projects ?? [];
  const [picked, setPicked] = useState<string>(project ?? "");
  const [level, setLevel] = useState<"view" | "manage">("view");
  const privateEnvs = orderedEnvironments(site.environments).map((e) => e.name);
  const [envs, setEnvs] = useState<string[]>(privateEnvs.slice(0, 1));
  const [failure, setFailure] = useState<string | null>(null);
  const chosen = picked || projects[0]?.id || "";
  const submit = () => {
    setFailure(null);
    grant.mutate(
      { project: chosen, level, environments: level === "view" ? envs : [] },
      { onSuccess: onClose, onError: (e) => setFailure(errorText(e, "The team could not be given access")) },
    );
  };
  return {
    loaded: !!data,
    projects,
    chosen,
    setPicked,
    level,
    setLevel,
    privateEnvs,
    envs,
    failure,
    submit,
    existing: (id: string) => data?.grants.find((g) => g.project_id === id),
    toggle: (name: string) => setEnvs((cur) => (cur.includes(name) ? cur.filter((e) => e !== name) : [...cur, name])),
    ready: !!chosen && (level === "manage" || envs.length > 0) && !grant.isPending,
  };
}

function NoProject({ site }: { site: string }) {
  return (
    <div className="space-y-1 rounded border border-dashed p-4 text-sm" data-testid="team-no-project">
      <p className="font-medium">No project to share with</p>
      <p className="text-muted-foreground">{site} is not linked to a project you can see. Link it from the project's Overview first.</p>
    </div>
  );
}

function TeamGrantForm({ site, f }: { site: Site; f: ReturnType<typeof useTeamGrantForm> }) {
  const own = site.permissions.own;
  const name = f.projects.find((p) => p.id === f.chosen)?.name ?? "the project";
  return (
    <div className="min-w-0 space-y-4">
      <fieldset className="space-y-2">
        <legend className="mb-2 text-sm font-medium">Project</legend>
        {f.projects.map((p) => (
          <label key={p.id} className={`flex cursor-pointer items-start gap-2 rounded border p-3 ${f.chosen === p.id ? "border-primary bg-primary/5" : ""}`}>
            <input type="radio" name="team-project" aria-label={p.name} className="mt-1" checked={f.chosen === p.id} onChange={() => f.setPicked(p.id)} />
            <span className="min-w-0">
              <span className="block font-medium">{p.name}</span>
              <span className="block text-xs text-muted-foreground">{existingNote(f.existing(p.id))}</span>
            </span>
          </label>
        ))}
      </fieldset>
      <fieldset className="space-y-2">
        <legend className="mb-2 text-sm font-medium">Access</legend>
        <LevelOption title="Can view" help="Everyone on the team opens the private environments you choose." checked={f.level === "view"} onPick={() => f.setLevel("view")} />
        <LevelOption
          title="Can manage"
          help="Leads and Members who are named people publish, promote and roll back. Everyone else on the team can view."
          checked={f.level === "manage"}
          disabled={!own}
          onPick={() => f.setLevel("manage")}
        >
          {!own && (
            <span className="mt-1 flex items-start gap-1.5 text-xs text-muted-foreground" data-testid="team-manage-why">
              <Lock className="mt-0.5 h-3 w-3 shrink-0" aria-hidden />
              {NOT_OWNER}
            </span>
          )}
        </LevelOption>
      </fieldset>
      {f.level === "view" && <TeamEnvironments site={site.name} f={f} />}
      <p className="text-xs text-muted-foreground" data-testid="team-follows">
        Anyone a Lead adds to {name}'s team gets this access. Removing someone from the team takes it away.
      </p>
      <Failure text={f.failure} />
    </div>
  );
}

function TeamEnvironments({ site, f }: { site: string; f: ReturnType<typeof useTeamGrantForm> }) {
  return (
    <fieldset className="space-y-2">
      <legend className="mb-2 text-sm font-medium">Environments</legend>
      {f.privateEnvs.map((e) => (
        <label key={e} className="flex items-center gap-2 text-sm">
          <input type="checkbox" aria-label={e} checked={f.envs.includes(e)} onChange={() => f.toggle(e)} />
          {e}
        </label>
      ))}
      {f.privateEnvs.length === 0 && <p className="text-xs text-muted-foreground">Every environment of {site} is public and needs no grant.</p>}
    </fieldset>
  );
}

function LevelOption({
  title,
  help,
  checked,
  disabled = false,
  onPick,
  children,
}: {
  title: string;
  help: string;
  checked: boolean;
  disabled?: boolean;
  onPick: () => void;
  children?: React.ReactNode;
}) {
  return (
    <label className={`flex items-start gap-2 rounded border p-3 ${checked ? "border-primary bg-primary/5" : ""} ${disabled ? "opacity-70" : "cursor-pointer"}`}>
      <input type="radio" name="team-level" aria-label={title} className="mt-1" checked={checked} disabled={disabled} onChange={onPick} />
      <span className="min-w-0">
        <span className="block font-medium">{title}</span>
        <span className="block text-xs text-muted-foreground">{help}</span>
        {children}
      </span>
    </label>
  );
}

/** ShareKind switches the Share dialog between people or personas and a project's team. */
export function ShareKind({ team, onPick }: { team: boolean; onPick: (team: boolean) => void }) {
  const tab = (on: boolean, label: string, pick: boolean) => (
    <button
      type="button"
      role="tab"
      aria-selected={on}
      className={`rounded-md px-3 py-1 text-sm ${on ? "bg-background font-medium shadow-sm" : "text-muted-foreground"}`}
      onClick={() => onPick(pick)}
    >
      {label}
    </button>
  );
  return (
    <div role="tablist" aria-label="Share with" className="inline-flex gap-1 rounded-lg bg-muted p-1">
      {tab(!team, "People or personas", false)}
      {tab(team, "A project's team", true)}
    </div>
  );
}
