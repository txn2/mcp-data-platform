import { useMemo, useState } from "react";
import { ChevronDown, ChevronUp } from "lucide-react";
import {
  atLeast,
  useProjectSecrets,
  useProjectUses,
  useUnlinkItem,
  type ProjectItem,
  type ProjectKind,
  type ProjectView,
} from "@/api/portal/hooks/projects";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { ItemSection, matchesItem } from "./ItemSection";
import { LinkItemDialog } from "./LinkItemDialog";
import {
  SiteAccessLine,
  UnlinkItemDialog,
  UnlinkSiteDialog,
} from "./ProjectSiteAccess";
import { errorText } from "./projectFormat";
import { SubProjectsTable, WorkWithin } from "./SubProjects";
import { SECTIONS, formatDate, listOf } from "./projectFormat";
import { useInPlace, type InPlace } from "./inPlace";
import { OpenedInPlace, PageText } from "./OpenedInPlace";
import { ProjectSecrets, SECRETS_TITLE, matchingSecrets } from "./ProjectSecrets";
import { UsedByWork, USES_TITLE, matchingUses } from "./UsedByWork";
import { useBriefShrunk, useCollapsedSections } from "./overviewPrefs";
import { KIND_ICON } from "./sectionIcons";

type Nav = (path: string) => void;

// ProjectOverview is a project's front page (#2892, #2996): the brief (or
// "No brief yet" when it is unwritten), then one section per kind of linked
// work, what the work uses and the project does not link, the stored secrets
// it uses (#3158), and last its sub-projects. A search above them narrows every section at once; a section with
// nothing in it is not shown. Include sub-projects lists every sub-project's
// work in one table labelled by project. A link in the brief to a knowledge
// page, an asset or a resource opens it in the brief's place (#3000).
export function ProjectOverview({
  view,
  location = "",
  onNavigate,
}: {
  view: ProjectView;
  location?: string;
  onNavigate: Nav;
}) {
  const [query, setQuery] = useState("");
  const [linking, setLinking] = useState<ProjectKind | "any" | null>(null);
  const [within, setWithin] = useState(false);
  const member = atLeast(view, "member");
  const place = useInPlace(
    `/projects/${encodeURIComponent(view.id)}`,
    location,
    onNavigate,
  );

  return (
    <div className="space-y-4">
      <Lead view={view} place={place} onNavigate={onNavigate} />
      <div className="flex flex-wrap items-center gap-2">
        <Input
          type="search"
          aria-label="Find in this project"
          placeholder="Find in this project"
          className="h-9 w-full sm:w-80"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
        />
        {(view.sub_projects?.length ?? 0) > 0 && (
          <label className="flex items-center gap-1.5 text-sm text-muted-foreground">
            <input
              type="checkbox"
              checked={within}
              onChange={(e) => setWithin(e.target.checked)}
            />
            Include sub-projects
          </label>
        )}
        {member && (
          <Button
            size="sm"
            variant="outline"
            className="ml-auto"
            onClick={() => setLinking("any")}
          >
            Link existing
          </Button>
        )}
      </div>
      <Work
        view={view}
        query={query}
        within={within}
        member={member}
        onNavigate={onNavigate}
        onLink={setLinking}
      />
      <SubProjectsTable view={view} onNavigate={onNavigate} />
      <p className="text-xs text-muted-foreground">
        Only what you can open is listed or counted.
      </p>
      {linking && (
        <LinkItemDialog
          view={view}
          kind={linking === "any" ? undefined : linking}
          onClose={() => setLinking(null)}
        />
      )}
    </div>
  );
}

/** Work is the project's own linked work and what it uses, or with Include sub-projects every sub-project's work; then the secrets of whichever is shown. */
function Work({
  view,
  query,
  within,
  member,
  onNavigate,
  onLink,
}: {
  view: ProjectView;
  query: string;
  within: boolean;
  member: boolean;
  onNavigate: Nav;
  onLink: (k: ProjectKind) => void;
}) {
  const uses = useProjectUses(view.id);
  const related = useProjectSecrets(view.id, within).data;
  const [collapsed, toggle] = useCollapsedSections(view.id);
  const secrets = (
    <ProjectSecrets
      view={view}
      secrets={related}
      query={query}
      collapsed={collapsed.has(SECRETS_TITLE)}
      onToggle={() => toggle(SECRETS_TITLE)}
      onNavigate={onNavigate}
      onLink={() => onLink("secret")}
    />
  );
  if (within)
    return (
      <>
        <WorkWithin view={view} query={query} onNavigate={onNavigate} />
        {secrets}
      </>
    );
  const foundSecret = matchingSecrets(related, query).length > 0;
  return (
    <>
      <OwnWork
        view={view}
        query={query}
        member={member}
        usesMatch={foundSecret || matchingUses(uses.data, query).length > 0}
        secretLinked={!!related?.named.some((s) => s.linked)}
        collapsed={collapsed}
        onToggle={toggle}
        onNavigate={onNavigate}
        onLink={onLink}
      />
      <UsedByWork
        view={view}
        uses={uses.data}
        loading={uses.isLoading}
        query={query}
        collapsed={collapsed.has(USES_TITLE)}
        onToggle={() => toggle(USES_TITLE)}
        onNavigate={onNavigate}
      />
      {secrets}
    </>
  );
}

/** BRIEF_TEMPLATE is the brief a new project starts with (internal/project briefTemplate). */
const BRIEF_TEMPLATE =
  "**Goal.** What this project is for, and by when.\n\n**Who it is for.**\n\n**Where we are.**\n\n**Decisions.**\n";

/** unwritten reports a brief nobody has written: empty, or the template unchanged (#2996). */
export function unwritten(body: string | undefined): boolean {
  const text = (body ?? "").trim();
  return text === "" || text === BRIEF_TEMPLATE.trim();
}

function NoBrief({ view, onNavigate }: { view: ProjectView; onNavigate: Nav }) {
  const brief = view.brief;
  const canWrite = atLeast(view, "member") && !!brief;
  return (
    <section
      aria-labelledby="brief"
      className="space-y-2 rounded-xl border border-dashed bg-card px-5 py-4"
    >
      <h2 id="brief" className="text-[15px] font-semibold">
        No brief yet
      </h2>
      <p className="text-sm text-muted-foreground">
        Say what this project is for, who it is for and where it stands, so the
        team and agents start from the same place.
      </p>
      {canWrite && (
        <Button
          size="sm"
          onClick={() =>
            onNavigate(
              `/projects/${encodeURIComponent(view.id)}/knowledge/${encodeURIComponent(brief!.id)}/edit`,
            )
          }
        >
          Write the brief
        </Button>
      )}
    </section>
  );
}

/** Lead is the top of the Overview: a page opened inside the project, else the brief, else the way to write one. */
function Lead({
  view,
  place,
  onNavigate,
}: {
  view: ProjectView;
  place: InPlace;
  onNavigate: Nav;
}) {
  if (place.trail.length > 0) {
    return (
      <OpenedInPlace
        view={view}
        place={place}
        home="Brief"
        onNavigate={onNavigate}
      />
    );
  }
  if (unwritten(view.brief?.body))
    return <NoBrief view={view} onNavigate={onNavigate} />;
  return (
    <Brief
      view={view}
      onNavigate={onNavigate}
      follow={place.follow}
    />
  );
}

/**
 * Brief is the project's brief. It can be shrunk to 200px, faded at the
 * bottom, and opened again; the choice is kept per project (#3000). Its
 * links go through follow, which opens a knowledge page, an asset or a
 * resource in its place.
 */
function Brief({
  view,
  onNavigate,
  follow,
}: {
  view: ProjectView;
  onNavigate: Nav;
  follow: Nav;
}) {
  const brief = view.brief!;
  const [shrunk, toggle] = useBriefShrunk(view.id);
  return (
    <section
      aria-labelledby="brief"
      className="space-y-2 rounded-xl border bg-card px-5 py-4"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 id="brief" className="text-[15px] font-semibold">
          Brief
        </h2>
        <span className="flex flex-wrap items-center gap-1">
          <span className="text-xs text-muted-foreground">
            {[brief.updated_by, formatDate(brief.updated_at)]
              .filter(Boolean)
              .join(" · ")}
            {" · "}
            <button
              type="button"
              className="text-primary hover:underline"
              onClick={() =>
                onNavigate(
                  `/projects/${encodeURIComponent(view.id)}/knowledge/${encodeURIComponent(brief.id)}`,
                )
              }
            >
              Open in Knowledge
            </button>
          </span>
          <Button
            variant="ghost"
            size="sm"
            aria-expanded={!shrunk}
            aria-controls="brief-body"
            onClick={toggle}
          >
            {shrunk ? (
              <ChevronDown className="size-4" aria-hidden />
            ) : (
              <ChevronUp className="size-4" aria-hidden />
            )}
            {shrunk ? "Show all" : "Show less"}
          </Button>
        </span>
      </div>
      <div
        id="brief-body"
        className={
          shrunk ? "relative max-h-[200px] overflow-hidden" : undefined
        }
      >
        <PageText body={brief.body ?? ""} follow={follow} />
        {shrunk && (
          <div
            aria-hidden="true"
            className="pointer-events-none absolute inset-x-0 bottom-0 h-[72px] bg-gradient-to-b from-transparent to-card"
          />
        )}
      </div>
    </section>
  );
}

/** NothingLinked is what stands for the sections of a project that links nothing; a linked secret has its own section. */
function NothingLinked({ member, secretLinked }: { member: boolean; secretLinked: boolean }) {
  if (secretLinked) return null;
  return (
    <p className="rounded-lg border border-dashed p-8 text-center text-sm text-muted-foreground">
      Nothing is linked yet.{" "}
      {member
        ? "Link existing sites, applications, automations, assets, resources, knowledge pages, connections and prompts."
        : ""}
    </p>
  );
}

/** OwnWork is the project's own linked work, one section per kind. */
function OwnWork({
  view,
  query,
  member,
  usesMatch,
  secretLinked,
  collapsed,
  onToggle,
  onNavigate,
  onLink,
}: {
  view: ProjectView;
  query: string;
  member: boolean;
  /** Something the work uses, or a secret, matches the search, so the search found something. */
  usesMatch: boolean;
  /** An administrator linked a secret, so something is linked. */
  secretLinked: boolean;
  collapsed: Set<string>;
  onToggle: (section: string) => void;
  onNavigate: Nav;
  onLink: (k: ProjectKind) => void;
}) {
  const unlink = useUnlinkItem(view.id);
  // unlinking is the item whose removal is being confirmed; removed is the
  // last one confirmed, named when the server refuses it.
  const [unlinking, setUnlinking] = useState<ProjectItem | null>(null);
  const [removed, setRemoved] = useState<ProjectItem | null>(null);
  const confirmUnlink = (it: ProjectItem) => {
    setRemoved(it);
    setUnlinking(null);
    unlink.mutate({ kind: it.kind, item: it.id });
  };
  const sections = useMemo(
    () =>
      SECTIONS.map((s) => ({
        ...s,
        items: s.kinds
          .flatMap((k) => view.items[k] ?? [])
          .filter((it) => matchesItem(it, query)),
      })).filter((s) => s.items.length > 0),
    [view.items, query],
  );
  const total = SECTIONS.reduce(
    (n, s) => n + s.kinds.reduce((m, k) => m + (view.items[k]?.length ?? 0), 0),
    0,
  );
  if (total === 0) return <NothingLinked member={member} secretLinked={secretLinked} />;
  if (sections.length === 0 && !usesMatch)
    return (
      <p className="text-sm text-muted-foreground">
        Nothing in this project matches the search.
      </p>
    );
  return (
    <>
      {unlink.isError && removed && (
        <p
          role="alert"
          className="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm text-destructive"
        >
          {removed.name} was not removed:{" "}
          {errorText(unlink.error, "the project could not be changed")}
        </p>
      )}
      {sections.map((s) => (
        <ItemSection
          key={s.title}
          title={s.title}
          kinds={s.kinds}
          items={s.items}
          hidden={s.kinds.reduce(
            (n, k) => n + (view.items_hidden?.[k] ?? 0),
            0,
          )}
          canUnlink={member}
          onNavigate={onNavigate}
          onUnlink={setUnlinking}
          onLink={member ? () => onLink(s.kinds[0]!) : undefined}
          list={listOf(s.kinds[0]!, view.id)}
          detail={
            s.kinds[0] === "site"
              ? (it) => <SiteAccessLine site={it.id} project={view.id} />
              : undefined
          }
          icon={KIND_ICON[s.kinds[0]!]}
          collapsed={collapsed.has(s.title)}
          onToggle={() => onToggle(s.title)}
        />
      ))}
      {unlinking?.kind === "site" && (
        <UnlinkSiteDialog
          site={unlinking.id}
          project={view.id}
          projectName={view.name}
          onClose={() => setUnlinking(null)}
          onConfirm={() => confirmUnlink(unlinking)}
        />
      )}
      {unlinking && unlinking.kind !== "site" && (
        <UnlinkItemDialog
          name={unlinking.name}
          projectName={view.name}
          onClose={() => setUnlinking(null)}
          onConfirm={() => confirmUnlink(unlinking)}
        />
      )}
    </>
  );
}
