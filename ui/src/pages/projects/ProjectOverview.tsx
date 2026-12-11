import { useMemo, useState } from "react";
import { atLeast, useUnlinkItem, type ProjectKind, type ProjectView } from "@/api/portal/hooks/projects";
import { MarkdownRenderer } from "@/components/renderers/MarkdownRenderer";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { ItemSection, inApp, matchesItem } from "./ItemSection";
import { LinkItemDialog } from "./LinkItemDialog";
import { SiteAccessLine, UnlinkSiteDialog } from "./ProjectSiteAccess";
import { SubProjectsTable, WorkWithin } from "./SubProjects";
import { KIND_LABEL, SECTIONS, formatDate, listOf } from "./projectFormat";

type Nav = (path: string) => void;

// ProjectOverview is a project's front page (#2892, #2996): the brief (or
// "No brief yet" when it is unwritten), then one section per kind of linked
// work, what the work uses and the project does not link, and last its
// sub-projects. A search above them narrows every section at once; a section with
// nothing in it is not shown. Include sub-projects lists every sub-project's
// work in one table labelled by project.
export function ProjectOverview({ view, onNavigate }: { view: ProjectView; onNavigate: Nav }) {
  const [query, setQuery] = useState("");
  const [linking, setLinking] = useState<ProjectKind | "any" | null>(null);
  const [within, setWithin] = useState(false);
  const member = atLeast(view, "member");

  return (
    <div className="space-y-4">
      {unwritten(view.brief?.body) ? <NoBrief view={view} onNavigate={onNavigate} /> : <Brief view={view} onNavigate={onNavigate} />}
      <div className="flex flex-wrap items-center gap-2">
        <Input type="search" aria-label="Find in this project" placeholder="Find in this project" className="h-9 w-full sm:w-80" value={query} onChange={(e) => setQuery(e.target.value)} />
        {(view.sub_projects?.length ?? 0) > 0 && (
          <label className="flex items-center gap-1.5 text-sm text-muted-foreground">
            <input type="checkbox" checked={within} onChange={(e) => setWithin(e.target.checked)} />
            Include sub-projects
          </label>
        )}
        {member && (
          <Button size="sm" variant="outline" className="ml-auto" onClick={() => setLinking("any")}>
            Link existing
          </Button>
        )}
      </div>
      <Work view={view} query={query} within={within} member={member} onNavigate={onNavigate} onLink={setLinking} />
      <SubProjectsTable view={view} onNavigate={onNavigate} />
      <p className="text-xs text-muted-foreground">Only what you can open is listed or counted.</p>
      {linking && <LinkItemDialog view={view} kind={linking === "any" ? undefined : linking} onClose={() => setLinking(null)} />}
    </div>
  );
}

/** Work is the project's own linked work and what it uses, or with Include sub-projects every sub-project's work. */
function Work({ view, query, within, member, onNavigate, onLink }: { view: ProjectView; query: string; within: boolean; member: boolean; onNavigate: Nav; onLink: (k: ProjectKind) => void }) {
  if (within) return <WorkWithin view={view} query={query} onNavigate={onNavigate} />;
  return (
    <>
      <OwnWork view={view} query={query} member={member} onNavigate={onNavigate} onLink={onLink} />
      <UsedByWork view={view} onNavigate={onNavigate} />
    </>
  );
}

/** BRIEF_TEMPLATE is the brief a new project starts with (internal/project briefTemplate). */
const BRIEF_TEMPLATE = "**Goal.** What this project is for, and by when.\n\n**Who it is for.**\n\n**Where we are.**\n\n**Decisions.**\n";

/** unwritten reports a brief nobody has written: empty, or the template unchanged (#2996). */
export function unwritten(body: string | undefined): boolean {
  const text = (body ?? "").trim();
  return text === "" || text === BRIEF_TEMPLATE.trim();
}

function NoBrief({ view, onNavigate }: { view: ProjectView; onNavigate: Nav }) {
  const brief = view.brief;
  const canWrite = atLeast(view, "member") && !!brief;
  return (
    <section aria-labelledby="brief" className="space-y-2 rounded-xl border border-dashed bg-card px-5 py-4">
      <h2 id="brief" className="text-[15px] font-semibold">
        No brief yet
      </h2>
      <p className="text-sm text-muted-foreground">Say what this project is for, who it is for and where it stands, so the team and agents start from the same place.</p>
      {canWrite && (
        <Button size="sm" onClick={() => onNavigate(`/projects/${encodeURIComponent(view.id)}/knowledge/${encodeURIComponent(brief!.id)}/edit`)}>
          Write the brief
        </Button>
      )}
    </section>
  );
}

/** UsedByWork is what the project's work reads and the project does not link (#2996); what the reader cannot open is counted. */
function UsedByWork({ view, onNavigate }: { view: ProjectView; onNavigate: Nav }) {
  const deps = view.uses?.unlinked ?? [];
  const hidden = view.uses?.hidden ?? 0;
  if (deps.length === 0 && hidden === 0) return null;
  return (
    <section aria-labelledby="used-by-work" className="overflow-hidden rounded-xl border bg-card">
      <div className="border-b px-4 py-2">
        <h2 id="used-by-work" className="text-[15px] font-semibold">
          Used by this project&apos;s work <span className="text-xs font-normal text-muted-foreground">{deps.length + hidden}</span>
        </h2>
        <p className="text-xs text-muted-foreground">Read by the work above and not linked to this project.</p>
      </div>
      <ul className="divide-y text-sm">
        {deps.map((d) => (
          <li key={`${d.kind}:${d.id}`} className="flex flex-wrap items-baseline gap-x-3 px-4 py-2">
            {d.path ? (
              <button type="button" className="font-medium hover:underline" onClick={() => onNavigate(inApp(d.path))}>
                {d.name || d.id}
              </button>
            ) : (
              <span className="font-medium">{d.name || d.id}</span>
            )}
            <span className="text-xs text-muted-foreground">{KIND_LABEL[d.kind] ?? d.kind}</span>
            <span className="text-xs text-muted-foreground">Used by {d.used_by.map((u) => u.name || "work you cannot open").join(", ")}</span>
          </li>
        ))}
      </ul>
      {hidden > 0 && <p className="border-t px-4 py-2 text-xs text-muted-foreground">{hidden} more you cannot open</p>}
    </section>
  );
}

function Brief({ view, onNavigate }: { view: ProjectView; onNavigate: Nav }) {
  const brief = view.brief!;
  return (
    <section aria-labelledby="brief" className="space-y-2 rounded-xl border bg-card px-5 py-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 id="brief" className="text-[15px] font-semibold">
          Brief
        </h2>
        <span className="text-xs text-muted-foreground">
          {[brief.updated_by, formatDate(brief.updated_at)].filter(Boolean).join(" · ")}
          {" · "}
          <button type="button" className="text-primary hover:underline" onClick={() => onNavigate(`/projects/${encodeURIComponent(view.id)}/knowledge/${encodeURIComponent(brief.id)}`)}>
            Open in Knowledge
          </button>
        </span>
      </div>
      <div className="text-sm">
        <MarkdownRenderer content={brief.body ?? ""} bare onNavigate={onNavigate} />
      </div>
    </section>
  );
}

/** OwnWork is the project's own linked work, one section per kind. */
function OwnWork({ view, query, member, onNavigate, onLink }: { view: ProjectView; query: string; member: boolean; onNavigate: Nav; onLink: (k: ProjectKind) => void }) {
  const unlink = useUnlinkItem(view.id);
  const [unlinking, setUnlinking] = useState<string | null>(null);
  const sections = useMemo(
    () =>
      SECTIONS.map((s) => ({ ...s, items: s.kinds.flatMap((k) => view.items[k] ?? []).filter((it) => matchesItem(it, query)) })).filter((s) => s.items.length > 0),
    [view.items, query],
  );
  const total = SECTIONS.reduce((n, s) => n + s.kinds.reduce((m, k) => m + (view.items[k]?.length ?? 0), 0), 0);
  if (total === 0) {
    return (
      <p className="rounded-lg border border-dashed p-8 text-center text-sm text-muted-foreground">
        Nothing is linked yet. {member ? "Link existing sites, applications, automations, assets, resources, knowledge pages, connections and prompts." : ""}
      </p>
    );
  }
  if (sections.length === 0) return <p className="text-sm text-muted-foreground">Nothing in this project matches the search.</p>;
  return (
    <>
      {sections.map((s) => (
        <ItemSection
          key={s.title}
          title={s.title}
          kinds={s.kinds}
          items={s.items}
          hidden={s.kinds.reduce((n, k) => n + (view.items_hidden?.[k] ?? 0), 0)}
          canUnlink={member}
          onNavigate={onNavigate}
          onUnlink={(it) => (it.kind === "site" ? setUnlinking(it.id) : unlink.mutate({ kind: it.kind, item: it.id }))}
          onLink={member ? () => onLink(s.kinds[0]!) : undefined}
          list={listOf(s.kinds[0]!, view.id)}
          detail={s.kinds[0] === "site" ? (it) => <SiteAccessLine site={it.id} project={view.id} /> : undefined}
        />
      ))}
      {unlinking && (
        <UnlinkSiteDialog
          site={unlinking}
          project={view.id}
          projectName={view.name}
          onClose={() => setUnlinking(null)}
          onConfirm={() => {
            unlink.mutate({ kind: "site", item: unlinking });
            setUnlinking(null);
          }}
        />
      )}
    </>
  );
}
