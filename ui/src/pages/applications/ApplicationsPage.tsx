import { useState } from "react";
import { Boxes } from "lucide-react";
import { useApplications, type ApplicationSummary } from "@/api/portal/hooks/applications";
import { EmptyState } from "@/components/patterns/EmptyState";
import { SectionCard } from "@/components/patterns/SectionCard";
import {
  GroupHeading,
  GroupToggle,
  ListFilters,
  groupByProject,
  useGroupByProject,
  useProjectListing,
  type ProjectListing,
} from "@/components/projects/ProjectListing";
import { ProjectScopedList } from "@/components/projects/ProjectScopedList";
import { RowProjects } from "@/components/projects/RowProjects";
import { AttributeCells, AttributeHeads, AttributeLine, ListedAttributes } from "@/components/attributes/ListedAttributes";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useIsMobile } from "@/hooks/useIsMobile";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { useAuthStore } from "@/stores/auth";
import { ImportApplicationDialog } from "./ImportApplicationDialog";
import { NewApplicationDialog } from "./NewApplicationDialog";
import { ApplicationStatus, needsAttention } from "./ApplicationStatus";
import { formatWhen } from "./applicationFormat";

// ApplicationsPage lists every application (#2411). Everyone signed in reads
// it and may record a new one; importing a bundle is an administrator's action,
// so its button appears for nobody else.
//
// The search (#2874) narrows the list as it is typed, ignoring case, on name,
// description and owner, and is kept in the address (?q=) so a filtered list
// survives a reload and can be linked. Every page of the list is read (#3043),
// so it is filtered here. Needs attention (?show=attention, #2950) keeps the applications
// whose status has something to do, or could not be read. On a narrow screen each application is one row: name, two
// lines of description, then owner, release and status.

/** readQuery is the search a page address carries. */
function readQuery(): string {
  return typeof window === "undefined" ? "" : (new URLSearchParams(window.location.search).get("q") ?? "");
}

/** keepQuery puts the search in the page address without a new history entry. */
function keepQuery(q: string) {
  const url = new URL(window.location.href);
  if (q) url.searchParams.set("q", q);
  else url.searchParams.delete("q");
  window.history.replaceState(window.history.state, "", url);
}

/** Which applications the list shows. */
type Show = "all" | "attention";

/** readShow is which applications a page address asks for. */
function readShow(): Show {
  return typeof window !== "undefined" && new URLSearchParams(window.location.search).get("show") === "attention" ? "attention" : "all";
}

/** keepShow puts which applications the list shows in the page address. */
function keepShow(show: Show) {
  const url = new URL(window.location.href);
  if (show === "attention") url.searchParams.set("show", show);
  else url.searchParams.delete("show");
  window.history.replaceState(window.history.state, "", url);
}

/** matches reports whether an application's name, description or owner holds q, ignoring case. */
export function matches(a: ApplicationSummary, q: string): boolean {
  const needle = q.trim().toLowerCase();
  if (!needle) return true;
  return [a.name, a.description, a.owner_email].some((field) => (field ?? "").toLowerCase().includes(needle));
}

interface Props {
  onNavigate: (path: string) => void;
}

export function ApplicationsPage({ onNavigate }: Props) {
  const { data, isLoading, error } = useApplications();
  const isAdmin = useAuthStore((s) => s.isAdmin());
  const [creating, setCreating] = useState(false);
  const [importing, setImporting] = useState(false);
  const [query, setQuery] = useState(readQuery);
  const [show, setShow] = useState(readShow);
  const open = (app: string) => onNavigate(`/applications/${encodeURIComponent(app)}`);
  const projects = useProjectListing("application", (data?.applications ?? []).map((a) => a.name));
  const [grouped, setGrouped] = useGroupByProject("applications");
  const all = (data?.applications ?? []).filter((a) => projects.keep(a.name));
  const search = (q: string) => {
    setQuery(q);
    keepQuery(q.trim());
  };

  const narrow = (s: Show) => {
    setShow(s);
    keepShow(s);
  };
  const attention = all.filter(needsAttention);

  const actions = (
    <ApplicationsActions
      count={all.length}
      attention={attention.length}
      query={query}
      onSearch={search}
      show={show}
      onShow={narrow}
      projects={projects}
      grouped={grouped}
      onGrouped={setGrouped}
      admin={isAdmin}
      onImport={() => setImporting(true)}
      onCreate={() => setCreating(true)}
    />
  );

  return (
    <div className="space-y-4">
      <SectionCard title="Applications" action={actions}>
        {projects.scoped ? (
          <ProjectScopedList kind="application" listing={projects} noun="applications" onNavigate={onNavigate} />
        ) : error || isLoading ? (
          <NotListed error={error} />
        ) : (
          <ListedAttributes kind="application" ids={all.map((a) => a.name)} onNavigate={onNavigate}>
            <Listed
              all={all}
              attention={attention}
              show={show}
              onAll={() => narrow("all")}
              query={query.trim()}
              onOpen={open}
              onClear={() => search("")}
              projects={projects}
              grouped={grouped}
              onNavigate={onNavigate}
            />
          </ListedAttributes>
        )}
      </SectionCard>
      {creating && (
        <NewApplicationDialog
          onNavigate={onNavigate}
          onClose={() => setCreating(false)}
          onCreated={(a) => {
            setCreating(false);
            open(a.id);
          }}
        />
      )}
      {importing && (
        <ImportApplicationDialog
          onClose={() => setImporting(false)}
          onImported={(name) => {
            setImporting(false);
            open(name);
          }}
        />
      )}
    </div>
  );
}

/** ApplicationsActions is the list's search, filters and buttons. */
function ApplicationsActions(p: {
  count: number;
  attention: number;
  query: string;
  onSearch: (q: string) => void;
  show: Show;
  onShow: (s: Show) => void;
  projects: ProjectListing;
  grouped: boolean;
  onGrouped: (on: boolean) => void;
  admin: boolean;
  onImport: () => void;
  onCreate: () => void;
}) {
  return (
    <div className="flex w-full flex-wrap items-center gap-2 sm:w-auto">
      {p.count > 0 && (
        <Input
          type="search"
          aria-label="Search applications"
          placeholder="Search by name, description or owner"
          className="h-9 w-full sm:w-80"
          value={p.query}
          onChange={(e) => p.onSearch(e.target.value)}
        />
      )}
      {p.count > 0 && (
        <SegmentedControl
          label="Show"
          value={p.show}
          onChange={p.onShow}
          options={[
            { value: "all", label: "Every application", text: `All ${p.count}` },
            { value: "attention", label: "Applications that need attention", text: `Needs attention ${p.attention}` },
          ]}
        />
      )}
      <ListFilters kind="application" listing={p.projects} />
      <GroupToggle on={p.grouped} onChange={p.onGrouped} />
      {p.admin && (
        <Button size="sm" variant="outline" onClick={p.onImport}>
          Import
        </Button>
      )}
      <Button size="sm" onClick={p.onCreate}>
        New application
      </Button>
    </div>
  );
}

/** Why there is no list yet: it is being read, or could not be. */
function NotListed({ error }: { error: Error | null }) {
  if (!error) return <p className="text-sm text-muted-foreground">Loading…</p>;
  return (
    <Alert variant="destructive">
      <AlertDescription>{error.message}</AlertDescription>
    </Alert>
  );
}

interface ListedProps {
  all: ApplicationSummary[];
  attention: ApplicationSummary[];
  show: Show;
  query: string;
  onAll: () => void;
  onOpen: (app: string) => void;
  onClear: () => void;
  projects: ProjectListing;
  grouped: boolean;
  onNavigate: (path: string) => void;
}

/** The applications being shown: all of them, or those that need attention. */
function Listed({ all, attention, show, onAll, ...list }: ListedProps) {
  const narrowed = show === "attention";
  if (narrowed && all.length > 0 && attention.length === 0) return <NoneNeedAttention onAll={onAll} />;
  return <ApplicationList applications={narrowed ? attention : all} attention={narrowed} {...list} />;
}

function NoneNeedAttention({ onAll }: { onAll: () => void }) {
  return (
    <div className="flex flex-col items-center gap-3 rounded-lg border border-dashed p-10 text-center" data-testid="applications-none-attention">
      <p className="text-base font-medium">No application needs attention</p>
      <Button variant="outline" size="sm" onClick={onAll}>
        Show all
      </Button>
    </div>
  );
}

function ApplicationList({
  applications,
  attention,
  query,
  onOpen,
  onClear,
  projects,
  grouped,
  onNavigate,
}: {
  applications: ApplicationSummary[];
  /** The list shows only the applications that need attention. */
  attention: boolean;
  query: string;
  onOpen: (app: string) => void;
  onClear: () => void;
  projects: ProjectListing;
  grouped: boolean;
  onNavigate: (path: string) => void;
}) {
  const mobile = useIsMobile();
  if (applications.length === 0) {
    return <EmptyState icon={Boxes}>No applications</EmptyState>;
  }
  const shown = applications.filter((a) => matches(a, query));
  if (shown.length === 0) {
    return (
      <div className="flex flex-col items-center gap-3 rounded-lg border border-dashed p-10 text-center" data-testid="applications-none-matched">
        <p className="text-base font-medium">No application matches {query}</p>
        <p className="text-sm text-muted-foreground">Nothing in an application&apos;s name, description or owner holds {query}.</p>
        <Button variant="outline" size="sm" onClick={onClear}>
          Clear the search
        </Button>
      </div>
    );
  }
  return (
    <div className="space-y-3">
      {(grouped ? groupByProject(shown, (a) => a.name, projects.tags) : [{ id: "-", title: "", rows: shown }]).map((g) => (
        <div key={g.id} className="space-y-1">
          {grouped && <GroupHeading group={g} onNavigate={onNavigate} />}
          {mobile ? (
            <ApplicationRows applications={g.rows} onOpen={onOpen} projects={projects} onNavigate={onNavigate} offerAdd={grouped && g.id === ""} />
          ) : (
            <ApplicationTable applications={g.rows} onOpen={onOpen} projects={projects} onNavigate={onNavigate} offerAdd={grouped && g.id === ""} />
          )}
        </div>
      ))}
      {query && (
        <p className="text-sm text-muted-foreground" data-testid="applications-matched">
          {shown.length} {shown.length === 1 ? "application matches" : "applications match"} {query}
        </p>
      )}
      {attention && !query && (
        <p className="text-sm text-muted-foreground">
          {shown.length} {shown.length === 1 ? "application needs" : "applications need"} attention
        </p>
      )}
    </div>
  );
}

/** releaseText is an application's current release in words. */
function releaseText(a: ApplicationSummary): string {
  return a.current_release > 0 ? `Release ${a.current_release}` : "Not released";
}

/** ApplicationRows is the list on a narrow screen: one row per application. */
function ApplicationRows({
  applications,
  onOpen,
  projects,
  onNavigate,
  offerAdd,
}: {
  applications: ApplicationSummary[];
  onOpen: (app: string) => void;
  projects: ProjectListing;
  onNavigate: (path: string) => void;
  offerAdd: boolean;
}) {
  return (
    <ul className="divide-y rounded-md border" data-testid="application-rows">
      {applications.map((a) => (
        <li key={a.id}>
          <button
            type="button"
            className="block w-full px-3 py-3 text-left hover:bg-muted/50"
            onClick={() => onOpen(a.id)}
            data-testid={`application-row-${a.id}`}
          >
            <span className="block font-medium">{a.name}</span>
            {a.description && <span className="mt-0.5 line-clamp-2 block text-sm text-muted-foreground">{a.description}</span>}
            <span className="mt-1.5 block text-sm text-muted-foreground">
              {a.owner_email} · {releaseText(a)}
            </span>
            <span className="mt-1.5 block">
              <ApplicationStatus application={a} />
            </span>
          </button>
          <div className="px-3 pb-2">
            <AttributeLine id={a.name} className="mb-1.5" />
            <RowProjects kind="application" id={a.name} name={a.name} refs={projects.tags[a.name]} onNavigate={onNavigate} offerAdd={offerAdd} />
          </div>
        </li>
      ))}
    </ul>
  );
}


function ApplicationTable({
  applications,
  onOpen,
  projects,
  onNavigate,
  offerAdd,
}: {
  applications: ApplicationSummary[];
  onOpen: (app: string) => void;
  projects: ProjectListing;
  onNavigate: (path: string) => void;
  offerAdd: boolean;
}) {
  return (
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead>Name</TableHead>
          <AttributeHeads className="text-foreground" />
          <TableHead>Status</TableHead>
          <TableHead>Owner</TableHead>
          <TableHead>Release</TableHead>
          <TableHead>Updated</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {applications.map((a) => (
          <TableRow
            key={a.id}
            className="cursor-pointer align-top"
            onClick={() => onOpen(a.id)}
            data-testid={`application-row-${a.id}`}
          >
            <TableCell className="whitespace-normal">
              <div className="font-medium">{a.name}</div>
              {a.description && (
                <div className="line-clamp-2 text-xs text-muted-foreground">{a.description}</div>
              )}
              <RowProjects kind="application" id={a.name} name={a.name} refs={projects.tags[a.name]} onNavigate={onNavigate} offerAdd={offerAdd} />
            </TableCell>
            <AttributeCells id={a.name} />
            <TableCell className="whitespace-normal">
              <ApplicationStatus application={a} />
            </TableCell>
            <TableCell className="text-sm">{a.owner_email}</TableCell>
            <TableCell>
              {a.current_release > 0 ? (
                <Badge variant="info">{a.current_release}</Badge>
              ) : (
                <Badge variant="muted">None</Badge>
              )}
            </TableCell>
            <TableCell className="text-sm text-muted-foreground">
              {formatWhen(a.updated_at)}
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}
