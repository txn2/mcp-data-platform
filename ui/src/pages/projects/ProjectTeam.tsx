import { useState } from "react";
import { atLeast, useRemoveMember, useSetMember, type ProjectMember, type ProjectRole, type ProjectView } from "@/api/portal/hooks/projects";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { ROLE_LABEL, errorText } from "./projectFormat";

const ROLES: ProjectRole[] = ["lead", "member", "viewer"];

/** who is how a team row names its person or persona. */
export function who(m: Pick<ProjectMember, "email" | "persona">): string {
  return m.email || (m.persona ? `Everyone in ${m.persona}` : "");
}

// ProjectTeam is who is on a project (#2892): the people and personas named
// on it, and those it takes from the projects above it. A Lead adds, removes
// and changes roles; the nearest project naming someone decides their role.
export function ProjectTeam({ view }: { view: ProjectView }) {
  const lead = atLeast(view, "lead");
  const set = useSetMember(view.id);
  const remove = useRemoveMember(view.id);
  const [address, setAddress] = useState("");
  const [role, setRole] = useState<ProjectRole>("member");
  const [failure, setFailure] = useState<string | null>(null);
  const fail = (e: unknown) => setFailure(errorText(e, "The team could not be changed"));

  const add = () => {
    setFailure(null);
    const v = address.trim();
    const target = v.includes("@") ? { email: v } : { persona: v };
    set.mutate({ ...target, role }, { onSuccess: () => setAddress(""), onError: fail });
  };

  return (
    <div className="space-y-4">
      <section aria-labelledby="team-own" className="rounded-xl border bg-card">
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
              <TableRow key={`${m.email}|${m.persona}`}>
                <TableCell className="whitespace-normal">{who(m)}</TableCell>
                <TableCell>
                  {lead ? (
                    <select
                      aria-label={`Role of ${who(m)}`}
                      className="h-8 rounded-md border bg-background px-2 text-sm"
                      value={m.role}
                      onChange={(e) => set.mutate({ email: m.email, persona: m.persona, role: e.target.value as ProjectRole }, { onError: fail })}
                    >
                      {ROLES.map((r) => (
                        <option key={r} value={r}>
                          {ROLE_LABEL[r]}
                        </option>
                      ))}
                    </select>
                  ) : (
                    ROLE_LABEL[m.role]
                  )}
                </TableCell>
                {lead && (
                  <TableCell className="text-right">
                    <Button variant="ghost" size="sm" aria-label={`Remove ${who(m)}`} onClick={() => remove.mutate({ email: m.email, persona: m.persona }, { onError: fail })}>
                      Remove
                    </Button>
                  </TableCell>
                )}
              </TableRow>
            ))}
          </TableBody>
        </Table>
        {lead && (
          <div className="flex flex-wrap items-end gap-2 border-t px-4 py-3">
            <div className="min-w-64 flex-1 space-y-1">
              <Label htmlFor="team-add">Add a person (email) or a persona</Label>
              <Input id="team-add" value={address} onChange={(e) => setAddress(e.target.value)} placeholder="name@example.com or analyst" />
            </div>
            <select aria-label="Role" className="h-9 rounded-md border bg-background px-2 text-sm" value={role} onChange={(e) => setRole(e.target.value as ProjectRole)}>
              {ROLES.map((r) => (
                <option key={r} value={r}>
                  {ROLE_LABEL[r]}
                </option>
              ))}
            </select>
            <Button size="sm" onClick={add} disabled={!address.trim() || set.isPending}>
              Add
            </Button>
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
