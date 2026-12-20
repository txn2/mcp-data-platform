import { useProjectSecrets, useProjects, type ProjectSecret } from "@/api/portal/hooks/projects";
import { byShortName, matchesSecret, SecretName, SecretReasons } from "@/components/projects/SecretReasons";
import type { ProjectParam } from "@/components/projects/projectParam";
import { relativeTime } from "@/components/provenance/parts";
import { Badge } from "@/components/ui/badge";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Names, Personas } from "./SecretCells";

// ProjectSecretsTable is the Secrets page filtered to a project (#3158): the
// secrets its work uses and the ones linked to it, each with why it is in the
// project. An application's own secret is among them, marked with its
// application and opening it, where it is managed.
export function ProjectSecretsTable({ param, q, onNavigate }: { param: ProjectParam; q: string; onNavigate: (path: string) => void }) {
  const { data, isLoading, error } = useProjectSecrets(param.project, param.sub);
  const all = data?.named ?? [];
  const shown = all.filter((s) => matchesSecret(s, q)).sort(byShortName);
  if (isLoading) return <p className="text-sm text-muted-foreground">Loading…</p>;
  if (error) return <p className="text-sm text-destructive">{error.message}</p>;
  if (all.length === 0) return <NoneInProject id={param.project} />;
  return (
    <div className="rounded-md border">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Name</TableHead>
            <TableHead>Why it is in this project</TableHead>
            <TableHead>Connections</TableHead>
            <TableHead>Personas</TableHead>
            <TableHead>Updated</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {shown.length === 0 && (
            <TableRow>
              <TableCell colSpan={5} className="py-6 text-center text-sm text-muted-foreground">
                No secrets match.
              </TableCell>
            </TableRow>
          )}
          {shown.map((s) => (
            <Row key={s.name} secret={s} onNavigate={onNavigate} />
          ))}
        </TableBody>
      </Table>
    </div>
  );
}

function NoneInProject({ id }: { id: string }) {
  const project = useProjects("active").data?.projects?.find((p) => p.id === id);
  return <p className="rounded-md border px-4 py-6 text-center text-sm text-muted-foreground">No secret belongs to {project?.name ?? "this project"}&apos;s work.</p>;
}

function Row({ secret: s, onNavigate }: { secret: ProjectSecret; onNavigate: (path: string) => void }) {
  return (
    <TableRow>
      <TableCell className="max-w-64 whitespace-normal break-words">
        <span className="flex flex-wrap items-center gap-1.5">
          <SecretName secret={s} onNavigate={onNavigate} />
          {s.application && <Badge variant="outline">Application {s.application}</Badge>}
        </span>
        {s.description && <div className="text-xs text-muted-foreground">{s.description}</div>}
      </TableCell>
      <TableCell className="min-w-[14rem] whitespace-normal break-words text-sm">
        <SecretReasons secret={s} onNavigate={onNavigate} />
      </TableCell>
      <TableCell className="max-w-64 whitespace-normal">
        <Names names={s.allow_connections} />
      </TableCell>
      <TableCell className="max-w-64 whitespace-normal">
        {/* An application's secret is for its own runs, and one not stored is for nobody. */}
        {!s.application && !s.not_stored && <Personas names={s.allow_personas} />}
      </TableCell>
      <TableCell className="whitespace-nowrap text-sm" title={s.updated_by}>
        {s.updated_at && relativeTime(s.updated_at)}
      </TableCell>
    </TableRow>
  );
}
