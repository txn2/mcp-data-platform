import { useState } from "react";
import { SheetButtons } from "../parts";

import { toastWithUndo, undoChange } from "@/api/changes";
import type { ProjectHeader } from "@/api/portal/hooks/projectHeader";
import { useItemsRefresh, type ListedItem } from "@/api/portal/hooks/projectItems";
import { useChangeAccess, useRemoveAccess } from "@/api/sites/access";
import { useSite, type Site } from "@/api/sites/site";
import { Button } from "@/components/ui/button";
import { ChecksField, RadioField } from "@/components/ui/choice-field";
import { Loading, Note, NotLoaded } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { teamAccess, type TeamAccess } from "./things";

type How = "view" | "manage" | "none";

/** The environments that not everyone can open. */
const closedOf = (site: Site) => site.environments.filter((e) => e.public_domains.length === 0);

/** Lets everyone on the team open a site, or changes what they can do with it. */
export function ShareSheet({ project, item, onClose }: { project: ProjectHeader; item: ListedItem; onClose: () => void }) {
  const site = useSite(item.id);
  const had = teamAccess(item, project.id);
  const title = had ? `Team access to “${item.name}”` : `Share “${item.name}” with the team`;
  if (site.data) return <Sharing site={site.data} project={project} had={had} title={title} onClose={onClose} />;
  return (
    <Sheet open title={title} onClose={onClose} dirty={false} footer={<Button type="button" variant="outline" onClick={onClose}>Cancel</Button>}>
      {site.isError ? <NotLoaded small what="The site" onRetry={() => void site.refetch()} /> : <Loading label="Loading the site" />}
    </Sheet>
  );
}

function Sharing({ site, project, had, title, onClose }: { site: Site; project: ProjectHeader; had?: TeamAccess; title: string; onClose: () => void }) {
  const before = beforeOf(had);
  const [how, setHow] = useState<How>(before.how);
  const [which, setWhich] = useState<string[]>(before.which);
  const change = useChangeAccess(site.name);
  const remove = useRemoveAccess(site.name);
  const refresh = useItemsRefresh(project.id);
  const busy = change.isPending || remove.isPending;
  const failure = change.error ?? remove.error;

  const done = ({ undo }: { undo?: Parameters<typeof undoChange>[0] }) => {
    onClose();
    void refresh();
    toastWithUndo(how === "none" ? `The team no longer has access to “${site.name}”` : `The team can now ${how} “${site.name}”`, undo && (() => undoChange(undo)), () => void refresh());
  };
  const save = () => {
    if (how === "none") remove.mutate({ project: project.id }, { onSuccess: done });
    else change.mutate({ project: project.id, level: how, environments: how === "view" ? which : [] }, { onSuccess: done });
  };
  return (
    <Sheet
      open
      title={title}
      about={how === "none" ? undefined : "Applies to all current and future team members. Access ends when a person leaves the team or the site is removed from the project."}
      onClose={onClose}
      dirty={how !== before.how || which.join() !== before.which.join()}
      busy={busy}
      onSubmit={save}
      failure={failure && <Note tone="error" title="Your changes could not be saved">{failure.message}</Note>}
      footer={<SheetButtons busy={busy} onClose={onClose}>{had ? "Save" : "Share"}</SheetButtons>}
    >
      <RadioField<How>
        label="Access"
        required
        value={how}
        onChange={setHow}
        options={choices(site, Boolean(had))}
      />
      {how === "view" && <Which site={site} which={which} onWhich={setWhich} />}
    </Sheet>
  );
}

const beforeOf = (had?: TeamAccess): { how: How; which: string[] } => ({ how: had?.level ?? "view", which: had?.environments ?? [] });

const choices = (site: Site, had: boolean) => [
  { value: "view" as const, label: "View", help: "Can open the addresses that are not public" },
  { value: "manage" as const, label: "Manage", help: "Leads and members can change files, release and share the site. Viewers and people added through a persona can only view it", reason: site.permissions.own ? undefined : "Only the owner or an administrator can select this" },
  ...(had ? [{ value: "none" as const, label: "No access", help: "The team loses access. Public pages remain public" }] : []),
];

function Which({ site, which, onWhich }: { site: Site; which: string[]; onWhich: (which: string[]) => void }) {
  const closed = closedOf(site);
  if (closed.length === 0) return <p className="text-muted-foreground">All addresses of this site are already public.</p>;
  return <ChecksField label="Addresses" help="Leave empty to include all addresses." value={which} onChange={onWhich} options={closed.map((e) => ({ value: e.name, label: e.name, help: site.addresses[e.name]?.replace(/^https?:\/\//, "") }))} />;
}
