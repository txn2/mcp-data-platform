import { useMemo, useState } from "react";
import { atLeast, useUnlinkItem, type ProjectKind, type ProjectView } from "@/api/portal/hooks/projects";
import { MarkdownRenderer } from "@/components/renderers/MarkdownRenderer";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { ItemSection, matchesItem } from "./ItemSection";
import { LinkItemDialog } from "./LinkItemDialog";
import { SubProjectsTable, WorkWithin } from "./SubProjects";
import { SECTIONS, formatDate, listOf } from "./projectFormat";

type Nav = (path: string) => void;

// ProjectOverview is a project's front page (#2892): its sub-projects on top
// when it has any (#2987), the brief, then one section per kind of linked
// work. A search above them narrows every section at once; a section with
// nothing in it is not shown. Include sub-projects lists every sub-project's
// work in one table labelled by project.
export function ProjectOverview({ view, onNavigate }: { view: ProjectView; onNavigate: Nav }) {
  const [query, setQuery] = useState("");
  const [linking, setLinking] = useState<ProjectKind | "any" | null>(null);
  const [within, setWithin] = useState(false);
  const member = atLeast(view, "member");

  return (
    <div className="space-y-4">
      <SubProjectsTable view={view} onNavigate={onNavigate} />
      {view.brief && <Brief view={view} onNavigate={onNavigate} />}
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
      {within ? <WorkWithin view={view} query={query} onNavigate={onNavigate} /> : <OwnWork view={view} query={query} member={member} onNavigate={onNavigate} onLink={setLinking} />}
      <p className="text-xs text-muted-foreground">Only what you can open is listed or counted.</p>
      {linking && <LinkItemDialog view={view} kind={linking === "any" ? undefined : linking} onClose={() => setLinking(null)} />}
    </div>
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
          canUnlink={member}
          onNavigate={onNavigate}
          onUnlink={(it) => unlink.mutate({ kind: it.kind, item: it.id })}
          onLink={member ? () => onLink(s.kinds[0]!) : undefined}
          list={listOf(s.kinds[0]!, view.id)}
        />
      ))}
    </>
  );
}
