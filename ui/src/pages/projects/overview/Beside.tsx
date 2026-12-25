import { useState } from "react";
import { Lock, Plus, TriangleAlert } from "lucide-react";
import { useQueryClient } from "@tanstack/react-query";

import { toastWithUndo, undoChange } from "@/api/changes";
import { type ProjectRow, PROJECTS } from "@/api/portal/hooks/projectHeader";
import { takeBackItems, useAddItems, useItemsRefresh, useSecretsHere, useTakeOut, useUsedHere } from "@/api/portal/hooks/projectItems";
import { useSubProjects } from "@/api/portal/hooks/projectList";
import type { ProjectDependency, ProjectSecret } from "@/api/portal/hooks/projects";
import { Button, IconButton } from "@/components/ui/button";
import { CheckField } from "@/components/ui/choice-field";
import { NotLoaded } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { inApp } from "@/lib/inApp";
import { toast } from "@/lib/toast";
import { plural, sayCount } from "@/lib/values";
import { useAuthStore } from "@/stores/auth";
import { NewProjectSheet } from "../list/NewProjectSheet";
import { LinkTo, PartCard } from "../parts";
import { sayLeads, takesSubProject, toProject, type Navigate, type PartProps } from "../words";
import { KINDS } from "./things";

const FEW = 6;
const ROW = "flex items-center gap-2.5 border-t py-1.5 first:border-t-0";

/** The projects right below this one. */
export function SubProjects(props: PartProps) {
  const can = props.may.write && takesSubProject(props.project);
  return can || props.project.sub_projects.length > 0 ? <SubProjectsCard {...props} can={can} /> : null;
}

function SubProjectsCard({ project, onNavigate, can }: PartProps & { can: boolean }) {
  const [adding, setAdding] = useState(false);
  const qc = useQueryClient();
  const none = project.sub_projects.length === 0;
  const read = useSubProjects(project.id, !none);
  const rows = read.data?.items ?? NO_ROWS;
  const active = rows.filter((p) => p.status !== "archived").length;
  const add = can && <IconButton label="New sub-project" variant="ghost" onClick={() => setAdding(true)}><Plus aria-hidden /></IconButton>;
  return (
    <PartCard title="Sub-projects" count={active || undefined} side={add}>
      {read.isLoadingError && <NotLoaded small what="The sub-projects" onRetry={() => void read.refetch()} />}
      {none && <p className="text-muted-foreground">None. Large work can be split into projects with their own team and work.</p>}
      <Rows rows={rows} onNavigate={onNavigate} />
      {adding && <NewProjectSheet inside={project} onClose={() => setAdding(false)} onNavigate={onNavigate} onChanged={() => void qc.invalidateQueries({ queryKey: PROJECTS })} />}
    </PartCard>
  );
}

const NO_ROWS: ProjectRow[] = [];

function Rows({ rows, onNavigate }: { rows: ProjectRow[]; onNavigate: Navigate }) {
  const [old, setOld] = useState(false);
  const [all, setAll] = useState(false);
  const shown = old ? rows : rows.filter((p) => p.status !== "archived");
  const archived = rows.filter((p) => p.status === "archived").length;
  return (
    <>
      <ul className="grid grid-cols-[minmax(0,1fr)]">
        {(all ? shown : shown.slice(0, FEW)).map((p) => (
          <li key={p.id} className={ROW}>
            <div className="min-w-0 flex-1">
              <LinkTo to={toProject(p.id)} onNavigate={onNavigate} className="font-medium"><span className="wrap-anywhere">{p.name}</span></LinkTo>
              <p className="text-xs text-muted-foreground">{p.status === "archived" && "Archived · "}{sayLeads(p.leads)}, <When at={p.updated_at} /></p>
            </div>
            {p.late > 0 && <span className="shrink-0 text-xs font-medium text-destructive">{sayCount(p.late)} late</span>}
          </li>
        ))}
      </ul>
      {shown.length > FEW && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${shown.length}`}</Button>}
      {archived > 0 && <CheckField label={`Also archived ones (${archived})`} value={old} onChange={setOld} />}
    </>
  );
}

const sayUse = (d: ProjectDependency): string => {
  const named = d.used_by.find((u) => u.name);
  if (!named) return "Used by something you cannot open";
  const more = d.used_by.length - 1;
  return `The ${KINDS[named.kind].one.toLowerCase()} “${named.name}”${more > 0 ? ` and ${more} more` : ""} ${more > 0 ? "use" : "uses"} it`;
};

/** What the project's work uses that nobody added to it. */
export function UsedHere({ project, may }: PartProps) {
  const read = useUsedHere(project.id);
  const add = useAddItems(project.id);
  const refresh = useItemsRefresh(project.id);
  const admin = useAuthStore((s) => s.isAdmin());
  if (read.isPending) return <PartCard title="Used here but not added"><p role="status" className="text-muted-foreground">Checking which items the automations and assets use…</p></PartCard>;
  if (read.isError) return <PartCard title="Used here but not added"><NotLoaded small what="What its work uses" onRetry={() => void read.refetch()} /></PartCard>;
  const { unlinked, hidden } = read.data;
  if (unlinked.length + hidden === 0) return null;
  const take = (d: ProjectDependency) => add.mutate([{ kind: d.kind, item: d.id }], {
    onSuccess: ({ applied, skipped }) => (applied.length
      ? toastWithUndo(`“${d.name || d.id}” added`, () => takeBackItems(project.id, applied), () => void refresh())
      : toast({ text: `It was not added: ${skipped[0]?.reason ?? "it is here already"}` })),
    onError: (e) => toast({ text: `It was not added: ${e.message}` }),
  });
  const canAdd = (d: ProjectDependency) => may.write && (d.kind !== "webhook_source" || admin);
  return (
    <PartCard title="Used here but not added">
      <p className="text-muted-foreground">{may.write ? "Automations and assets in this project use these items. Add them so the team can see them. It does not give anyone access." : "This project also uses these items."}</p>
      <ul className="grid grid-cols-[minmax(0,1fr)]">
        {unlinked.map((d) => {
          const Icon = KINDS[d.kind].icon;
          return (
            <li key={`${d.kind}:${d.id}`} className={ROW}>
              <Icon aria-hidden className="size-4 shrink-0 text-muted-foreground" />
              <div className="min-w-0 flex-1">
                <span className="font-medium wrap-anywhere">{d.name || d.id}</span>
                <p className="text-xs wrap-anywhere text-muted-foreground">{sayUse(d)}</p>
              </div>
              {canAdd(d) && <Button type="button" variant="outline" aria-label={`Add ${d.name || d.id}`} busy={add.isPending && add.variables[0]?.item === d.id && "Adding…"} onClick={() => take(d)}>Add</Button>}
            </li>
          );
        })}
      </ul>
      {hidden > 0 && <p className="flex items-center gap-1.5 text-muted-foreground"><Lock aria-hidden className="size-3.25 shrink-0" />{sayCount(hidden)} {unlinked.length ? "more " : ""}that you cannot open.</p>}
    </PartCard>
  );
}

/** The stored secrets the project's work uses. Never a value, and names only for whoever may know them. */
export function SecretsHere({ project, onNavigate }: PartProps) {
  const read = useSecretsHere(project.id);
  const admin = useAuthStore((s) => s.isAdmin());
  if (read.isPending) return null;
  if (read.isError) return <PartCard title="Secrets its work uses"><NotLoaded small what="The secrets" onRetry={() => void read.refetch()} /></PartCard>;
  const { named, hidden } = read.data;
  if (named.length + hidden === 0) return null;
  return (
    <PartCard title="Secrets its work uses" side={admin && <Button type="button" variant="link" className="px-1" onClick={() => onNavigate("/admin/secrets")}>Open Secrets</Button>}>
      <ul className="grid grid-cols-[minmax(0,1fr)] empty:hidden">{named.map((s) => <SecretRow key={s.name} project={project.id} secret={s} admin={admin} onNavigate={onNavigate} />)}</ul>
      {hidden > 0 && <p className="text-muted-foreground">{named.length ? `${sayCount(hidden)} more this project’s work uses.` : `${plural(hidden, "secret")} this project’s work uses.`}{!admin && " An administrator can see which."}</p>}
    </PartCard>
  );
}

const shortName = (s: ProjectSecret) => (s.application ? s.name.slice(s.name.lastIndexOf("/") + 1) : s.name);

function AboutSecret({ secret: { reasons: [why, ...more], people = 0, updated_at: at } }: { secret: ProjectSecret }) {
  return (
    <>
      {why?.text}{more.length > 0 && `, and ${plural(more.length, "more reason")}`}
      {people > 0 && ` · ${plural(people, "person has", "people have")} saved their own`}
      {at && <> · Changed <When at={at} /></>}
    </>
  );
}

function SecretRow({ project, secret: s, admin, onNavigate }: { project: string; secret: ProjectSecret; admin: boolean; onNavigate: Navigate }) {
  const out = useTakeOut(project);
  const refresh = useItemsRefresh(project);
  const name = shortName(s);
  const drop = () => out.mutate({ kind: "secret", item: s.name }, {
    onSuccess: ({ undo }) => toastWithUndo(`“${name}” taken out of the project`, undo && (() => undoChange(undo)), () => void refresh()),
    onError: (e) => toast({ text: `It was not taken out: ${e.message}` }),
  });
  return (
    <li className={ROW}>
      <div className="min-w-0 flex-1">
        {s.path ? <LinkTo to={inApp(s.path)} onNavigate={onNavigate} className="font-medium"><span className="wrap-anywhere">{name}</span></LinkTo> : <span className="font-medium wrap-anywhere">{name}</span>}
        <p className="text-xs wrap-anywhere text-muted-foreground"><AboutSecret secret={s} /></p>
        {s.not_stored && <p className="flex items-start gap-1 text-xs text-destructive"><TriangleAlert aria-hidden className="mt-0.5 size-3.25 shrink-0" />Nobody has saved it. What uses it does not work until someone does.</p>}
      </div>
      {admin && s.linked && <Button type="button" variant="ghost" aria-label={`Take out ${name}`} busy={out.isPending && "Taking it out…"} onClick={drop}>Take out</Button>}
    </li>
  );
}
