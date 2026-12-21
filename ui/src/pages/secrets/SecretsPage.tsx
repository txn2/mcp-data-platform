import { useEffect, useMemo, useState } from "react";
import { KeySquare, Plus } from "lucide-react";
import { usePersonas, useSecrets } from "@/api/admin/hooks";
import type { Secret } from "@/api/admin/types";
import { useItemsProjects } from "@/api/portal/hooks/projects";
import { EmptyState } from "@/components/patterns/EmptyState";
import { SearchInput } from "@/components/patterns/SearchInput";
import { ProjectFilter } from "@/components/projects/ProjectFilter";
import { useProjectParam, type ProjectParam } from "@/components/projects/projectParam";
import { relativeTime } from "@/components/provenance/parts";
import { WaitingBadge } from "@/components/secrets/WaitingBadge";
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
import { useIsMobile } from "@/hooks/useIsMobile";
import { ProjectSecretsTable } from "./ProjectSecretsTable";
import { Names, Personas } from "./SecretCells";
import { placeholder } from "./secretForm";
import { filterSecrets, readSearch, readWaiting, writeSearch, writeWaiting } from "./secretFilter";
import { ValueFilter } from "./ValueFilter";

// SecretsPage lists the stored secrets (#2051): what each is for, the
// connections it may be sent through and who may use it. A row opens the
// secret's editor. No value is ever shown; the server never returns one. The
// search box (#2352) narrows the table by name, description, connection and
// persona, and is kept in the address, as are the Project filter (#3158): a
// project shows the secrets its work uses, an application's own included, and
// the Value filter (#3199): those created with no value yet.

export function SecretsPage({
  onNavigate,
}: {
  onNavigate: (path: string) => void;
}) {
  const { data, isLoading, isError } = useSecrets();
  const secrets = useMemo(() => data?.secrets ?? [], [data]);
  const [{ q, waiting }, setFilter] = useListFilter();
  const [param, setParam] = useProjectParam();
  const filtered = secrets.length > 0 || !!param.project || waiting;

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-2">
        {filtered && (
          <SearchInput
            aria-label="Search secrets"
            placeholder="Search secrets"
            value={q}
            onChange={(e) => {
              const text = e.target.value;
              setFilter((f) => ({ ...f, q: text }));
            }}
            className="w-full max-w-sm"
          />
        )}
        <ProjectFilter kind="secret" value={param} onChange={setParam} />
        {filtered && <ValueFilter waiting={waiting} onChange={(next) => setFilter((f) => ({ ...f, waiting: next }))} />}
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
      {!isLoading && !isError && (
        <SecretsList secrets={secrets} q={q} onlyWaiting={waiting} param={param} onNavigate={onNavigate} />
      )}
    </div>
  );
}

/** SecretsList is the secrets the page's filters leave: a project's, or the stored ones. */
function SecretsList({
  secrets,
  q,
  onlyWaiting,
  param,
  onNavigate,
}: {
  secrets: Secret[];
  q: string;
  onlyWaiting: boolean;
  param: ProjectParam;
  onNavigate: (path: string) => void;
}) {
  const waiting = secrets.filter((s) => s.waiting);
  if (onlyWaiting && waiting.length === 0) return <NoneWaiting />;
  if (param.project && param.project !== "none") {
    const names = waiting.map((s) => s.name);
    return <ProjectSecretsTable param={param} q={q} waiting={names} onlyWaiting={onlyWaiting} onNavigate={onNavigate} />;
  }
  if (secrets.length === 0) return <NoSecrets />;
  return (
    <SecretsTable
      secrets={onlyWaiting ? waiting : secrets}
      q={q}
      unrelated={param.project === "none"}
      onNavigate={onNavigate}
    />
  );
}

function NoneWaiting() {
  return (
    <p className="rounded-md border bg-card px-4 py-6 text-sm text-muted-foreground">
      No secret is waiting for a value.
    </p>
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
  const phone = useIsMobile();
  const none = unrelated && !projects ? "Loading…" : "No secrets match.";
  if (phone) return <SecretCards secrets={shown} none={none} onNavigate={onNavigate} />;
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
                {none}
              </TableCell>
            </TableRow>
          )}
          {shown.map((s) => (
            <TableRow
              key={s.name}
              className="cursor-pointer"
              onClick={() => onNavigate(pageOf(s))}
            >
              <TableCell className="max-w-80 whitespace-normal break-words">
                <NameAndState secret={s} onNavigate={onNavigate} />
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

const pageOf = (s: Secret) => `/admin/secrets/${encodeURIComponent(s.name)}`;

/** NameAndState opens the secret, marked while it has no value. */
function NameAndState({ secret: s, onNavigate }: { secret: Secret; onNavigate: (path: string) => void }) {
  return (
    <div className="flex flex-wrap items-center gap-x-1.5 gap-y-1">
      <button
        type="button"
        onClick={(e) => {
          e.stopPropagation();
          onNavigate(pageOf(s));
        }}
        className="break-all text-left font-medium text-primary hover:underline"
      >
        {s.name}
      </button>
      {s.waiting && <WaitingBadge />}
    </div>
  );
}

/** SecretCards is the list on a phone: each secret's name, whether it waits and what it is for. */
function SecretCards({ secrets, none, onNavigate }: { secrets: Secret[]; none: string; onNavigate: (path: string) => void }) {
  if (secrets.length === 0) return <p className="py-6 text-center text-sm text-muted-foreground">{none}</p>;
  return (
    <ul className="space-y-3">
      {secrets.map((s) => (
        <li key={s.name} className="space-y-2 rounded-lg border bg-card px-4 py-3">
          <NameAndState secret={s} onNavigate={onNavigate} />
          {s.description && <p className="break-words text-sm text-muted-foreground">{s.description}</p>}
        </li>
      ))}
    </ul>
  );
}

interface ListFilter {
  q: string;
  waiting: boolean;
}

// useListFilter is the search text and the Value filter, read from the
// address once and written back to it on every change, so a filtered view can
// be linked and survives a reload.
function useListFilter(): [ListFilter, React.Dispatch<React.SetStateAction<ListFilter>>] {
  const [filter, setFilter] = useState<ListFilter>(() => {
    const search = typeof window === "undefined" ? "" : window.location.search;
    return { q: readSearch(search), waiting: readWaiting(search) };
  });
  useEffect(() => {
    if (typeof window === "undefined") return;
    const params = writeWaiting(writeSearch(new URLSearchParams(window.location.search), filter.q), filter.waiting);
    const query = params.toString();
    window.history.replaceState(window.history.state, "", `${window.location.pathname}${query ? `?${query}` : ""}`);
  }, [filter]);
  return [filter, setFilter];
}
