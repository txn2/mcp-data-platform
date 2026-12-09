import { useMemo, useState } from "react";
import { atLeast, useUnlinkItem, type ProjectKind, type ProjectView } from "@/api/portal/hooks/projects";
import { MarkdownRenderer } from "@/components/renderers/MarkdownRenderer";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { ItemSection, matchesItem } from "./ItemSection";
import { LinkItemDialog } from "./LinkItemDialog";
import { SECTIONS, formatDate } from "./projectFormat";

// ProjectOverview is a project's front page (#2892): the brief on top, then
// one section per kind of linked work. A search above them narrows every
// section at once; a section with nothing in it is not shown.
export function ProjectOverview({ view, onNavigate }: { view: ProjectView; onNavigate: (path: string) => void }) {
  const [query, setQuery] = useState("");
  const [linking, setLinking] = useState<ProjectKind | "any" | null>(null);
  const unlink = useUnlinkItem(view.id);
  const member = atLeast(view, "member");
  const sections = useMemo(
    () =>
      SECTIONS.map((s) => ({ ...s, items: s.kinds.flatMap((k) => view.items[k] ?? []).filter((it) => matchesItem(it, query)) })).filter((s) => s.items.length > 0),
    [view.items, query],
  );
  const total = SECTIONS.reduce((n, s) => n + s.kinds.reduce((m, k) => m + (view.items[k]?.length ?? 0), 0), 0);

  return (
    <div className="space-y-4">
      {view.brief && (
        <section aria-labelledby="brief" className="space-y-2 rounded-xl border bg-card px-5 py-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h2 id="brief" className="text-[15px] font-semibold">
              Brief
            </h2>
            <span className="text-xs text-muted-foreground">
              {[view.brief.updated_by, formatDate(view.brief.updated_at)].filter(Boolean).join(" · ")}
              {" · "}
              <button type="button" className="text-primary hover:underline" onClick={() => onNavigate(`/projects/${encodeURIComponent(view.id)}/knowledge/${encodeURIComponent(view.brief!.id)}`)}>
                Open in Knowledge
              </button>
            </span>
          </div>
          <div className="text-sm">
            <MarkdownRenderer content={view.brief.body ?? ""} bare onNavigate={onNavigate} />
          </div>
        </section>
      )}
      <div className="flex flex-wrap items-center gap-2">
        <Input type="search" aria-label="Find in this project" placeholder="Find in this project" className="h-9 w-full sm:w-80" value={query} onChange={(e) => setQuery(e.target.value)} />
        {member && (
          <Button size="sm" variant="outline" className="ml-auto" onClick={() => setLinking("any")}>
            Link existing
          </Button>
        )}
      </div>
      {sections.map((s) => (
        <ItemSection
          key={s.title}
          title={s.title}
          kinds={s.kinds}
          items={s.items}
          canUnlink={member}
          onNavigate={onNavigate}
          onUnlink={(it) => unlink.mutate({ kind: it.kind, item: it.id })}
          onLink={member ? () => setLinking(s.kinds[0]!) : undefined}
        />
      ))}
      {total === 0 && (
        <p className="rounded-lg border border-dashed p-8 text-center text-sm text-muted-foreground">
          Nothing is linked yet. {member ? "Link existing sites, applications, automations, assets, knowledge pages, resource folders, connections and prompts." : ""}
        </p>
      )}
      {total > 0 && sections.length === 0 && <p className="text-sm text-muted-foreground">Nothing in this project matches the search.</p>}
      <p className="text-xs text-muted-foreground">Only what you can open is listed or counted.</p>
      {linking && <LinkItemDialog project={view.id} kind={linking === "any" ? undefined : linking} onClose={() => setLinking(null)} />}
    </div>
  );
}
