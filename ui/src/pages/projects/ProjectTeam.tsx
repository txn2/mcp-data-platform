import { useState } from "react";
import { useSharePersonas } from "@/api/portal/hooks";
import { Loader2 } from "lucide-react";
import { atLeast, useRemoveMember, useSetMember, type MemberRef, type ProjectMember, type ProjectRole, type ProjectView } from "@/api/portal/hooks/projects";
import { RecipientSearch, type Recipient } from "@/components/share/RecipientSearch";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { cn } from "@/lib/utils";
import { ROLE_LABEL, errorText } from "./projectFormat";

const ROLES: ProjectRole[] = ["lead", "member", "viewer"];

/** who is how a team row names its person or persona; a persona the platform does not have reads as unknown (#2988). */
export function who(m: Pick<ProjectMember, "email" | "persona"> & { unknown_persona?: boolean }): string {
  if (m.email) return m.email;
  if (!m.persona) return "";
  return m.unknown_persona ? `Unknown persona ${m.persona}` : `Everyone in ${m.persona}`;
}

/** memberKey is a team entry's key: "p:<address>" for a person, "g:<persona>" for a persona. */
function memberKey(m: MemberRef): string {
  return m.email ? `p:${m.email.toLowerCase()}` : `g:${m.persona ?? ""}`;
}

/** Saving is a change that has not been answered yet: an add, or a role change. */
type Saving = "add" | "role";

// ProjectTeam is who is on a project (#2892). A Lead adds, removes and
// changes roles; the nearest project naming someone decides their role. Each
// change shows at once while it saves (#3000): an added row is tinted and
// marked Saving…, a removed row leaves with a line saying so, a changed role
// is held with Saving… beside it, and a refused change puts the row back and
// says why.
export function ProjectTeam({ view }: { view: ProjectView }) {
  const lead = atLeast(view, "lead");
  const set = useSetMember(view.id);
  const remove = useRemoveMember(view.id);
  const personas = useSharePersonas(lead).data?.personas ?? [];
  const external = new Set(personas.filter((p) => p.external).map((p) => p.name));
  const [role, setRole] = useState<ProjectRole>("member");
  const [failure, setFailure] = useState<string | null>(null);
  const [saving, setSaving] = useState<Record<string, Saving>>({});
  const [removing, setRemoving] = useState<{ key: string; who: string }[]>([]);
  const onTeam = new Set(view.team.own.map(memberKey));
  const adding = Object.values(saving).includes("add");

  // track marks one change as saving until it is answered, and shows a
  // refusal as "<who> was not <done>: <the platform's reason>".
  const track = (k: string, mark: Saving, run: Promise<unknown>, refused: string) => {
    setFailure(null);
    setSaving((s) => ({ ...s, [k]: mark }));
    run
      .catch((e: unknown) => setFailure(`${refused}: ${errorText(e, "the team could not be changed")}`))
      .finally(() =>
        setSaving((s) => {
          const { [k]: _done, ...rest } = s;
          return rest;
        }),
      );
  };

  // People and personas are chosen, never typed (#2988): a persona comes from
  // the platform's own list, and an external one cannot be chosen.
  const add = (r: Recipient) => {
    const target = r.kind === "group" ? { persona: r.persona } : { email: r.email };
    track(memberKey(target), "add", set.mutateAsync({ ...target, role }), `${who(target)} was not added`);
  };
  const changeRole = (m: ProjectMember, next: ProjectRole) =>
    track(memberKey(m), "role", set.mutateAsync({ email: m.email, persona: m.persona, role: next }), `The role of ${who(m)} was not changed`);
  const drop = (m: ProjectMember) => {
    const k = memberKey(m);
    setFailure(null);
    setRemoving((list) => [...list, { key: k, who: who(m) }]);
    remove
      .mutateAsync({ email: m.email, persona: m.persona })
      .catch((e: unknown) => setFailure(`${who(m)} was not removed: ${errorText(e, "the team could not be changed")}`))
      .finally(() => setRemoving((list) => list.filter((r) => r.key !== k)));
  };

  return (
    <div className="space-y-4">
      <section aria-labelledby="team-own" aria-busy={adding || removing.length > 0 || Object.keys(saving).length > 0} className="rounded-xl border bg-card">
        <h2 id="team-own" className="border-b px-4 py-2 text-[15px] font-semibold">
          On this project <span className="text-xs font-normal text-muted-foreground">{view.team.own.length}</span>
        </h2>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Person or persona</TableHead>
              <TableHead>Role</TableHead>
              {lead && (
                <TableHead>
                  <span className="sr-only">Actions</span>
                </TableHead>
              )}
            </TableRow>
          </TableHeader>
          <TableBody>
            {view.team.own.map((m) => (
              <TeamRow key={memberKey(m)} m={m} lead={lead} saving={saving[memberKey(m)]} onRole={(r) => changeRole(m, r)} onRemove={() => drop(m)} />
            ))}
          </TableBody>
        </Table>
        {removing.map((r) => (
          <p key={r.key} role="status" className="flex items-center gap-2 border-t px-4 py-2 text-sm text-muted-foreground">
            <Loader2 aria-hidden="true" className="size-3.5 animate-spin" />
            Removing {r.who}…
          </p>
        ))}
        {lead && (
          <div className="flex flex-wrap items-start gap-2 border-t px-4 py-3">
            <div className="min-w-64 flex-1">
              <RecipientSearch
                personas={personas}
                has={new Map()}
                picked={onTeam}
                onPick={add}
                disabled={adding}
                placeholder="Add people or personas"
                copy={{ guestDetail: "Not signed in yet", footer: "Not here? Type their full email address to add them." }}
                blocked={(r) => (r.kind === "group" && r.persona && external.has(r.persona) ? "External persona: its people cannot be on a project" : undefined)}
              />
            </div>
            <select aria-label="Role" disabled={adding} className="h-11 rounded-md border bg-background px-2 text-sm disabled:opacity-55" value={role} onChange={(e) => setRole(e.target.value as ProjectRole)}>
              {ROLES.map((r) => (
                <option key={r} value={r}>
                  {ROLE_LABEL[r]}
                </option>
              ))}
            </select>
          </div>
        )}
      </section>
      {failure && (
        <Alert variant="destructive">
          <AlertDescription>{failure}</AlertDescription>
        </Alert>
      )}
      {view.team.inherited.length > 0 && (
        <section aria-labelledby="team-inherited" className="rounded-xl border bg-card">
          <h2 id="team-inherited" className="border-b px-4 py-2 text-[15px] font-semibold">
            From the projects above
          </h2>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Person or persona</TableHead>
                <TableHead>Role</TableHead>
                <TableHead>Named on</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {view.team.inherited.map((m) => (
                <TableRow key={`${m.project_id}|${m.email}|${m.persona}`}>
                  <TableCell className="whitespace-normal">{who(m)}</TableCell>
                  <TableCell>{ROLE_LABEL[m.role]}</TableCell>
                  <TableCell>{m.from_name || "A project above"}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </section>
      )}
      <p className="text-xs text-muted-foreground">Leads change the project and its team. Members add work, pages and resources. Viewers read.</p>
    </div>
  );
}

/** TeamRow is one person or persona on the project's own team; a row that is saving is held until the platform answers (#3000). */
function TeamRow({ m, lead, saving, onRole, onRemove }: { m: ProjectMember; lead: boolean; saving?: Saving; onRole: (r: ProjectRole) => void; onRemove: () => void }) {
  const busy = (
    <span className="inline-flex items-center gap-1 text-xs text-muted-foreground">
      <Loader2 aria-hidden="true" className="size-3 animate-spin" />
      Saving…
    </span>
  );
  return (
    <TableRow aria-busy={!!saving} className={cn(saving === "add" && "bg-primary/5")}>
      <TableCell className="whitespace-normal">{who(m)}</TableCell>
      <TableCell>
        {lead ? (
          <span className="inline-flex items-center gap-2">
            <select
              aria-label={`Role of ${who(m)}`}
              className="h-8 rounded-md border bg-background px-2 text-sm disabled:opacity-60"
              value={m.role}
              disabled={!!saving}
              onChange={(e) => onRole(e.target.value as ProjectRole)}
            >
              {ROLES.map((r) => (
                <option key={r} value={r}>
                  {ROLE_LABEL[r]}
                </option>
              ))}
            </select>
            {saving === "role" && busy}
          </span>
        ) : (
          ROLE_LABEL[m.role]
        )}
      </TableCell>
      {lead && (
        <TableCell className="text-right">
          {saving === "add" ? (
            <span className="inline-flex h-6 items-center gap-1 rounded-full bg-muted px-2 text-xs text-muted-foreground">
              <Loader2 aria-hidden="true" className="size-3 animate-spin" />
              Saving…
            </span>
          ) : (
            <Button variant="ghost" size="sm" aria-label={`Remove ${who(m)}`} disabled={!!saving} onClick={onRemove}>
              Remove
            </Button>
          )}
        </TableCell>
      )}
    </TableRow>
  );
}
