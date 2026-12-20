import { useEffect, useMemo, useState } from "react";
import { KeySquare, Plus } from "lucide-react";
import { usePersonas, useSecrets } from "@/api/admin/hooks";
import type { Secret } from "@/api/admin/types";
import { useItemsProjects } from "@/api/portal/hooks/projects";
import { EmptyState } from "@/components/patterns/EmptyState";
import { SearchInput } from "@/components/patterns/SearchInput";
import { ProjectFilter } from "@/components/projects/ProjectFilter";
import { useProjectParam } from "@/components/projects/projectParam";
import { relativeTime } from "@/components/provenance/parts";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { ProjectSecretsTable } from "./ProjectSecretsTable";
import { Names, Personas } from "./SecretCells";
import { placeholder } from "./secretForm";
import { filterSecrets, readSearch, writeSearch } from "./secretFilter";

// SecretsPage lists the stored secrets (#2051): what each is for, the
// connections it may be sent through and who may use it. A row opens the
// secret's editor. No value is ever shown; the server never returns one. The
// search box (#2352) narrows the table by name, description, connection and
// persona, and is kept in the address, as is the Project filter (#3158): a
// project shows the secrets its work uses, an application's own included.

export function SecretsPage({
  onNavigate,
}: {
  onNavigate: (path: string) => void;
}) {
  const { data, isLoading, isError } = useSecrets();
  const secrets = useMemo(() => data?.secrets ?? [], [data]);
  const [q, setQ] = useSearchParam();
  const [param, setParam] = useProjectParam();
  const inOne = !!param.project && param.project !== "none";

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-2">
        {(secrets.length > 0 || param.project) && (
          <SearchInput
            aria-label="Search secrets"
            placeholder="Search secrets"
            value={q}
            onChange={(e) => setQ(e.target.value)}
            className="w-full max-w-sm"
          />
        )}
        <ProjectFilter kind="secret" value={param} onChange={setParam} />
        <Button
          type="button"
          size="sm"
          className="ml-auto"
          onClick={() => onNavigate("/admin/secrets/new")}
        >
          <Plus />
          New secret
        </Button>
      </div>
      {isError && (
        <Alert variant="destructive" className="py-2">
          <AlertDescription>The secrets could not be read.</AlertDescription>
        </Alert>
      )}
      {inOne ? (
        <ProjectSecretsTable param={param} q={q} onNavigate={onNavigate} />
      ) : (
        !isLoading &&
        !isError &&
        (secrets.length === 0 ? (
          <NoSecrets />
        ) : (
          <SecretsTable
            secrets={secrets}
            q={q}
            unrelated={param.project === "none"}
            onNavigate={onNavigate}
          />
        ))
      )}
    </div>
  );
}

function NoSecrets() {
  return (
    <EmptyState icon={KeySquare} className="py-10">
      <p className="font-medium text-foreground">No secret yet.</p>
      <p className="mx-auto mt-1.5 max-w-lg">
        A secret is a value a script or an agent puts into an API request
        without ever holding it, such as a password typed into a vendor&rsquo;s
        login form. The request names it as {placeholder("name")}, and the
        platform fills it in as the request is sent.
      </p>
    </EmptyState>
  );
}

/** SecretsTable is the stored secrets the search leaves, and with unrelated only those no project's work uses. */
function SecretsTable({
  secrets,
  q,
  unrelated,
  onNavigate,
}: {
  secrets: Secret[];
  q: string;
  unrelated: boolean;
  onNavigate: (path: string) => void;
}) {
  const { data: personaData } = usePersonas();
  const personaNames = useMemo(
    () => (personaData?.personas ?? []).map((p) => p.name),
    [personaData],
  );
  const projects = useItemsProjects(
    "secret",
    unrelated ? secrets.map((s) => s.name) : [],
  ).data;
  const shown = useMemo(
    () =>
      filterSecrets(secrets, q, personaNames).filter(
        (s) => !unrelated || projects?.[s.name]?.length === 0,
      ),
    [secrets, q, personaNames, unrelated, projects],
  );
  return (
    <div className="rounded-md border">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Name</TableHead>
            <TableHead>Description</TableHead>
            <TableHead>Connections</TableHead>
            <TableHead>Personas</TableHead>
            <TableHead>Updated</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {shown.length === 0 && (
            <TableRow>
              <TableCell
                colSpan={5}
                className="py-6 text-center text-sm text-muted-foreground"
              >
                {unrelated && !projects ? "Loading…" : "No secrets match."}
              </TableCell>
            </TableRow>
          )}
          {shown.map((s) => (
            <TableRow
              key={s.name}
              className="cursor-pointer"
              onClick={() =>
                onNavigate(`/admin/secrets/${encodeURIComponent(s.name)}`)
              }
            >
              <TableCell className="max-w-64 whitespace-normal break-words">
                <div className="font-medium">{s.name}</div>
                <div className="font-mono text-xs text-muted-foreground">
                  {placeholder(s.name, s.kind)}
                </div>
              </TableCell>
              <TableCell className="max-w-80 whitespace-normal break-words text-sm text-muted-foreground">
                {s.description}
              </TableCell>
              <TableCell className="max-w-64 whitespace-normal">
                <Names names={s.allow_connections} />
              </TableCell>
              <TableCell className="max-w-64 whitespace-normal">
                <Personas names={s.allow_personas} />
              </TableCell>
              <TableCell
                className="whitespace-nowrap text-sm"
                title={s.updated_by}
              >
                {relativeTime(s.updated_at)}
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  );
}

// useSearchParam is the search text, read from the address once and written
// back to it on every change, so a filtered view can be linked and survives a
// reload.
function useSearchParam(): [string, (q: string) => void] {
  const [q, setQ] = useState(() =>
    typeof window === "undefined" ? "" : readSearch(window.location.search),
  );
  useEffect(() => {
    if (typeof window === "undefined") return;
    const query = writeSearch(new URLSearchParams(window.location.search), q).toString();
    window.history.replaceState(window.history.state, "", `${window.location.pathname}${query ? `?${query}` : ""}`);
  }, [q]);
  return [q, setQ];
}
