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
    toastWithUndo(how === "none" ? `The team has no access of its own to “${site.name}” now` : `The team can ${how} “${site.name}” now`, undo && (() => undoChange(undo)), () => void refresh());
  };
  const save = () => {
    if (how === "none") remove.mutate({ project: project.id }, { onSuccess: done });
    else change.mutate({ project: project.id, level: how, environments: how === "view" ? which : [] }, { onSuccess: done });
  };
  return (
    <Sheet
      open
      title={title}
      about={how === "none" ? undefined : "Everyone on the team gets this access, also people who join later. It ends when they leave, or when the site is taken out of the project."}
      onClose={onClose}
      dirty={how !== before.how || which.join() !== before.which.join()}
      busy={busy}
      onSubmit={save}
      failure={failure && <Note tone="error" title="It was not saved">{failure.message}</Note>}
      footer={<SheetButtons busy={busy} onClose={onClose}>{had ? "Save" : "Share"}</SheetButtons>}
    >
      <RadioField<How>
        label="They can"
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
  { value: "view" as const, label: "View", help: "See the addresses that are not public" },
  { value: "manage" as const, label: "Manage", help: "Leads and Members who are on the team by name change files, release and share it. Viewers, and people who are on the team through a persona, only view", reason: site.permissions.own ? undefined : "Only its owner or an administrator can choose this" },
  ...(had ? [{ value: "none" as const, label: "No access from the project", help: "The team loses its access. Public pages stay open to everyone" }] : []),
];

function Which({ site, which, onWhich }: { site: Site; which: string[]; onWhich: (which: string[]) => void }) {
  const closed = closedOf(site);
  if (closed.length === 0) return <p className="text-muted-foreground">Every address of this site is public already.</p>;
  return <ChecksField label="Which addresses" help="If you choose no address, they can open all of them." value={which} onChange={onWhich} options={closed.map((e) => ({ value: e.name, label: e.name, help: site.addresses[e.name]?.replace(/^https?:\/\//, "") }))} />;
}
