import { ChevronsLeft, ChevronsRight, Menu, Search, Shield, Star } from "lucide-react";
import { IconButton } from "@/components/ui/button";
import type { NavBadge } from "./useNavBadges";
import { inBar } from "./bar";
import { isNavActive, portalNavItems, type PortalSection } from "./navItems";
import { BarButton } from "./NavMark";

/** What the bar can open beside itself. */
export type PanelName = "favorites" | "all" | "admin" | "here";

interface Props {
  sections: PortalSection[];
  /** The reader's address, query and hash included. */
  at: string;
  badges: Record<string, NavBadge>;
  isAdmin: boolean;
  open: PanelName | null;
  onOpen: (panel: PanelName) => void;
  onGo: (path: string) => void;
}

const sectionAt = (sections: PortalSection[], at: string) => sections.find((s) => isNavActive(s.path, at))?.path;

/**
 * The bar on the left: the sections the reader chose, then Favorites, More and
 * Admin. It never holds more than fits, so nothing is ever below its edge.
 */
export function Rail({ sections, at, badges, isAdmin, open, onOpen, onGo, chosen, bare, onBare, adminList = false }: Props & {
  chosen: string[];
  /** Only icons, for more room. */
  bare: boolean;
  onBare: (bare: boolean) => void;
  /** The page has no list of the admin pages beside it, so Admin opens that instead of the first of them. */
  adminList?: boolean;
}) {
  const inAdmin = at.startsWith("/admin");
  const lists = inAdmin && adminList ? { "aria-expanded": open === "admin", "aria-haspopup": "dialog" as const } : undefined;
  const here = sectionAt(sections, at);
  const shown = inBar(sections, chosen, here);
  return (
    <nav aria-label="Sections" className="flex min-h-0 flex-col border-r bg-card px-1.5 pt-1.5 pb-1 max-md:hidden">
      <div className="grid min-h-0 flex-1 content-start gap-0.5 overflow-y-auto">
        {shown.map((s) => (
          <BarButton key={s.path} icon={s.icon} label={s.label} badge={badges[s.path]} bare={bare} on={s.path === here} aria-current={s.path === here ? "page" : undefined} onClick={() => onGo(s.path)} />
        ))}
      </div>
      <div className="mt-1 grid gap-0.5 border-t pt-1">
        <BarButton icon={Star} label="Favorites" bare={bare} on={open === "favorites"} aria-expanded={open === "favorites"} aria-haspopup="dialog" onClick={() => onOpen("favorites")} />
        <BarButton icon={Menu} label="More" badge={behindMore(badges, shown)} bare={bare} on={open === "all"} aria-expanded={open === "all"} aria-haspopup="dialog" onClick={() => onOpen("all")} />
        {isAdmin && <BarButton icon={Shield} label="Admin" bare={bare} on={inAdmin} aria-current={inAdmin ? "page" : undefined} {...lists} onClick={() => (lists ? onOpen("admin") : onGo("/admin"))} />}
        <IconButton label={bare ? "Expand sidebar" : "Collapse sidebar"} className="w-full text-muted-foreground" onClick={() => onBare(!bare)}>
          {bare ? <ChevronsRight /> : <ChevronsLeft />}
        </IconButton>
      </div>
    </nav>
  );
}

const ON_A_PHONE = ["/", "/feedback", "/chat", "/work", "/projects"];
/** Someone outside the organization has no Chat, no Work and no Projects. */
const FROM_OUTSIDE = ["/", "/feedback", "/assets"];

/** The badges of what is behind More, as one. */
function behindMore(badges: Record<string, NavBadge>, shown: PortalSection[]): NavBadge | undefined {
  const rest = Object.entries(badges).filter(([path, b]) => b.count > 0 && portalNavItems.some((s) => s.path === path) && !shown.some((s) => s.path === path));
  if (rest.length === 0) return undefined;
  return { count: rest.reduce((n, [, b]) => n + b.count, 0), label: rest.map(([, b]) => b.label).join(", ") };
}

/** On a phone, the bar at the bottom, where a thumb reaches it. */
export function PhoneBar({ sections, at, badges, open, onOpen, onGo, onSearch }: Omit<Props, "isAdmin"> & { onSearch: () => void }) {
  const shown = (sections.some((s) => s.path === "/work") ? ON_A_PHONE : FROM_OUTSIDE).flatMap((path) => sections.find((s) => s.path === path) ?? []);
  const here = sectionAt(sections, at);
  const elsewhere = !shown.some((s) => s.path === here) && !at.startsWith("/search");
  return (
    <nav aria-label="Sections" className="grid auto-cols-fr grid-flow-col border-t bg-card p-1 pb-[max(0.25rem,env(safe-area-inset-bottom))] md:hidden">
      {shown.map((s) => (
        <BarButton key={s.path} phone icon={s.icon} label={s.label} badge={badges[s.path]} on={s.path === here} aria-current={s.path === here ? "page" : undefined} onClick={() => onGo(s.path)} />
      ))}
      <BarButton phone icon={Search} label="Search" on={at.startsWith("/search")} aria-haspopup="dialog" onClick={onSearch} />
      <BarButton phone icon={Menu} label="More" badge={behindMore(badges, shown)} on={elsewhere} aria-expanded={open !== null} aria-haspopup="dialog" onClick={() => onOpen("all")} />
    </nav>
  );
}
