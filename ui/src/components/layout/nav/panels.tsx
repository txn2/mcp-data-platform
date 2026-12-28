import { useState } from "react";
import { ArrowRight, BookOpen, Boxes, ChevronRight, FolderKanban, Pin, Settings, Shield, Star } from "lucide-react";
import { useProjects } from "@/api/portal/hooks/projects";
import { useInfiniteKnowledgePages } from "@/api/portal/hooks/knowledge-pages";
import { useFavorites, useSetFavorite, type LibraryItem } from "@/api/portal/hooks/library";
import { useViews } from "@/api/portal/hooks/views";
import { SearchInput } from "@/components/patterns/SearchInput";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { NotLoaded, Say } from "@/components/ui/say";
import { Skeleton } from "@/components/ui/skeleton";
import { LIBRARY_KINDS } from "@/pages/search/kinds";
import { libraryItemPath } from "@/lib/libraryPath";
import { useDebounced } from "@/lib/useDebounced";
import { cn } from "@/lib/utils";
import type { Bar } from "./bar";
import { adminNavGroups, isNavActive, SECTION_GROUPS, type PortalSection } from "./navItems";
import { PanelGroup, PanelRow, ROW } from "./PanelRow";
import type { NavBadge } from "./useNavBadges";

/** Beyond this many a list gets a box to find one in it. */
const FEW = 7;

const has = (text: string, find: string) => find.trim().toLowerCase().split(/\s+/).every((word) => text.toLowerCase().includes(word));

function Find({ value, onChange, label }: { value: string; onChange: (value: string) => void; label: string }) {
  return (
    <SearchInput
      type="search"
      value={value}
      placeholder={label}
      aria-label={label}
      onChange={(e) => onChange(e.target.value)}
      onKeyDown={(e) => {
        // The first Escape clears what was typed. The next one closes the panel.
        if (e.key !== "Escape" || !value) return;
        e.stopPropagation();
        e.preventDefault();
        onChange("");
      }}
    />
  );
}

function NoneHas({ find, onAll }: { find: string; onAll: () => void }) {
  return (
    <p role="status" className="px-1.5 text-muted-foreground wrap-anywhere">
      No results for “{find.trim()}”. <Button variant="link" className="h-auto px-0" onClick={onAll}>Show all</Button>
    </p>
  );
}

function Waiting({ what }: { what: string }) {
  return (
    <div className="grid gap-3 px-1.5 py-2" role="status">
      <span className="sr-only">Loading {what}</span>
      <Skeleton className="h-3.5 w-4/5" />
      <Skeleton className="h-3.5 w-3/5" />
      <Skeleton className="h-3.5 w-4/5" />
    </div>
  );
}

/** The administration pages by subject, with a box to find one. */
export function AdminPanel({ at, onGo }: { at: string; onGo: (path: string) => void }) {
  const [find, setFind] = useState("");
  const groups = adminNavGroups
    .map((g) => ({ ...g, items: g.items.filter((i) => has(`${i.label} ${g.label}`, find)) }))
    .filter((g) => g.items.length > 0);
  return (
    <>
      <Find value={find} onChange={setFind} label="Search admin pages" />
      {groups.map((g) => (
        <PanelGroup key={g.label} label={g.label}>
          {g.items.map((i) => <PanelRow key={i.path} label={i.label} find={find} here={isNavActive(i.path, at)} onClick={() => onGo(i.path)} />)}
        </PanelGroup>
      ))}
      {groups.length === 0 && <NoneHas find={find} onAll={() => setFind("")} />}
    </>
  );
}


/** Everything the reader starred, newest first. */
export function FavoritesPanel({ at, onGo }: { at: string; onGo: (path: string) => void }) {
  const [find, setFind] = useState("");
  const { data, isPending, isError, refetch } = useFavorites({ limit: 200 });
  if (isPending) return <Waiting what="your favorites" />;
  if (isError) return <NotLoaded small what="Your favorites" onRetry={() => void refetch()} />;
  if (data.length === 0) {
    return (
      <Say small icon={Star} title="No favorites yet" actions={<Button variant="outline" onClick={() => onGo("/assets")}>Go to Assets</Button>}>
        Select the star next to an item to add it to your favorites.
      </Say>
    );
  }
  const shown = data.filter((f) => has(`${f.name} ${LIBRARY_KINDS[f.kind].one}`, find));
  return (
    <>
      {data.length > FEW && <Find value={find} onChange={setFind} label="Search favorites" />}
      <ul className="grid grid-cols-[minmax(0,1fr)] gap-px">
        {shown.map((f) => <Favorite key={`${f.kind}:${f.id}`} item={f} find={find} here={at.split(/[?#]/)[0] === libraryItemPath(f)} onGo={onGo} />)}
      </ul>
      {shown.length === 0 && <NoneHas find={find} onAll={() => setFind("")} />}
    </>
  );
}

function Favorite({ item, find, here, onGo }: { item: LibraryItem; find: string; here: boolean; onGo: (path: string) => void }) {
  const set = useSetFavorite();
  const { one: word, icon } = LIBRARY_KINDS[item.kind];
  return (
    <li className="flex items-center gap-0.5">
      <PanelRow icon={icon} label={item.name} detail={word} find={find} here={here} onClick={() => onGo(libraryItemPath(item))} />
      <ActionMenu
        label={`More actions for ${item.name}`}
        groups={[[{ id: "remove", label: "Remove from favorites", icon: Star, onSelect: () => set.mutate({ kind: item.kind, id: item.id, on: false }) }]]}
      />
    </li>
  );
}

/** Every section with what it is for, and which of them stand in the bar. */
export function SectionsPanel({ sections, at, badges, bar, phone, isAdmin, onGo, onOpen }: {
  sections: PortalSection[];
  at: string;
  badges: Record<string, NavBadge>;
  bar: Bar;
  phone: boolean;
  isAdmin: boolean;
  onGo: (path: string) => void;
  onOpen: (panel: "favorites" | "admin") => void;
}) {
  return (
    <>
      {!phone && (
        <p className="px-1.5 text-muted-foreground">
          Pin up to eight sections to the sidebar. {bar.full && <b role="status">The sidebar is full. Unpin a section first.</b>}
        </p>
      )}
      {SECTION_GROUPS.map((group) => {
        const items = sections.filter((s) => s.group === group);
        return items.length > 0 && (
          <PanelGroup key={group} label={group}>
            {items.map((s) => (
              <div key={s.path} className="flex items-center gap-0.5">
                <PanelRow strong icon={s.icon} label={s.label} detail={s.purpose} badge={badges[s.path]} here={isNavActive(s.path, at)} onClick={() => onGo(s.path)} />
                {!phone && s.path !== "/" && <PinButton section={s} bar={bar} />}
              </div>
            ))}
          </PanelGroup>
        );
      })}
      {phone && (
        <PanelGroup label="Also">
          <Further icon={Star} label="Favorites" onClick={() => onOpen("favorites")} />
          {isAdmin && <Further icon={Shield} label="Administration" onClick={() => onOpen("admin")} />}
          <PanelRow strong icon={Settings} label="Settings" here={isNavActive("/settings", at)} onClick={() => onGo("/settings")} />
        </PanelGroup>
      )}
    </>
  );
}

function PinButton({ section, bar }: { section: PortalSection; bar: Bar }) {
  const on = bar.paths.includes(section.path);
  const reason = !on && bar.full ? "The sidebar is full. Unpin a section first." : undefined;
  return (
    <Button
      type="button"
      variant="ghost"
      size="icon"
      aria-pressed={on}
      aria-label={`Pin ${section.label}`}
      title={reason ? undefined : on ? "Unpin" : "Pin"}
      reason={reason}
      className={cn("text-muted-foreground", on && "text-link [&_svg]:fill-current")}
      onClick={() => bar.toggle(section.path)}
    >
      <Pin aria-hidden />
    </Button>
  );
}

function Further({ icon: Icon, label, onClick }: { icon: typeof Star; label: string; onClick: () => void }) {
  return (
    <button type="button" className={ROW} onClick={onClick}>
      <Icon aria-hidden className="size-4 shrink-0 text-muted-foreground" />
      <span className="min-w-0 flex-1 font-medium">{label}</span>
      <ChevronRight aria-hidden className="size-4 shrink-0 text-muted-foreground" />
    </button>
  );
}

interface Listed {
  path: string;
  label: string;
}

/** What is in the section the reader is in, one press away. */
function InSection({ what, icon, items, pending, failed, onRetry, empty, all, at, onGo, find, onFind, group }: {
  /** "projects": in "Loading projects" and "Find in projects". */
  what: string;
  icon: typeof Star;
  items: Listed[];
  pending: boolean;
  failed: boolean;
  onRetry: () => void;
  empty: string;
  all: Listed;
  at: string;
  onGo: (path: string) => void;
  find: string;
  onFind: (find: string) => void;
  group?: string;
}) {
  const route = at.split(/[?#]/)[0] ?? "";
  if (pending) return <Waiting what={what} />;
  if (failed) return <NotLoaded small what={`Your ${what}`} onRetry={onRetry} />;
  return (
    <>
      {(items.length > FEW || find) && <Find value={find} onChange={onFind} label={`Search ${what}`} />}
      <PanelRow icon={ArrowRight} label={all.label} here={route === all.path} onClick={() => onGo(all.path)} />
      {items.length > 0 && (
        <PanelGroup label={group}>
          {items.map((i) => <PanelRow key={i.path} icon={icon} label={i.label} find={find} here={route === i.path || route.startsWith(`${i.path}/`)} onClick={() => onGo(i.path)} />)}
        </PanelGroup>
      )}
      {items.length === 0 && (find ? <NoneHas find={find} onAll={() => onFind("")} /> : <p className="px-1.5 text-muted-foreground">{empty}</p>)}
    </>
  );
}

interface HereProps {
  at: string;
  onGo: (path: string) => void;
}

function ProjectsHere({ at, onGo }: HereProps) {
  const [find, setFind] = useState("");
  const q = useProjects();
  const items = (q.data?.projects ?? []).filter((p) => has(p.name, find)).map((p) => ({ path: `/projects/${encodeURIComponent(p.id)}`, label: p.name }));
  return <InSection what="projects" icon={FolderKanban} items={items} pending={q.isPending} failed={q.isError} onRetry={() => void q.refetch()} empty="No projects yet." all={{ path: "/projects", label: "All projects" }} at={at} onGo={onGo} find={find} onFind={setFind} />;
}

function KnowledgeHere({ at, onGo }: HereProps) {
  const [find, setFind] = useState("");
  const asked = useDebounced(find.trim(), 300);
  const q = useInfiniteKnowledgePages(asked ? { q: asked } : undefined);
  const items = (q.data?.data ?? []).map((p) => ({ path: `/knowledge/pages/${encodeURIComponent(p.id)}`, label: p.title }));
  return <InSection what="pages" icon={BookOpen} items={items} pending={q.isLoading && !find} failed={q.isError} onRetry={() => void q.refetch()} empty="No pages yet." all={{ path: "/knowledge/pages", label: "All pages" }} at={at} onGo={onGo} find={find} onFind={setFind} />;
}

function AssetsHere({ at, onGo }: HereProps) {
  const [find, setFind] = useState("");
  const q = useViews();
  const items = (q.data ?? []).filter((v) => has(v.name, find)).map((v) => ({ path: `/views/${encodeURIComponent(v.id)}`, label: v.name }));
  return <InSection what="views" icon={Boxes} items={items} pending={q.isPending} failed={q.isError} onRetry={() => void q.refetch()} empty="No saved views yet. Set filters in Assets, then select “Save view”." all={{ path: "/assets", label: "All assets" }} at={at} onGo={onGo} find={find} onFind={setFind} />;
}

/** The panel of a section. Its title is also what the button says that opens it. */
const HERE: Record<string, { title: string; Panel: React.ComponentType<HereProps> }> = {
  "/projects": { title: "Your projects", Panel: ProjectsHere },
  "/knowledge": { title: "Page topics", Panel: KnowledgeHere },
  "/assets": { title: "Saved views", Panel: AssetsHere },
  "/admin": { title: "Admin menu", Panel: AdminPanel },
};

/** What stands beside the bar in a section, if the section has something to list there. */
export const panelOf = (section: string | undefined) => (section ? HERE[section] : undefined);
