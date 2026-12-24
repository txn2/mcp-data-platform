import { accountNavItems, adminNavGroups, portalNavItems, type NavItem } from "@/components/layout/nav/navItems";
import { portalSectionVisible, type ResolvedPortal } from "@/lib/portalAccess";

export interface Place extends NavItem {
  where: string;
}

/** Every page the reader can go to by its name: sections, their account, administration. */
export function placesFor(portal: ResolvedPortal, isAdmin: boolean): Place[] {
  return [
    ...portalNavItems.filter((s) => portalSectionVisible(s.path, portal)).map((s) => ({ ...s, where: "Section" })),
    ...accountNavItems.map((s) => ({ ...s, where: "Your account" })),
    ...(isAdmin ? adminNavGroups.flatMap((g) => g.items.map((i) => ({ ...i, where: `Administration, ${g.label}` }))) : []),
  ];
}

/** The pages whose name has what was typed: at the start of a word, or anywhere from two letters on. */
export function matchPlaces(places: Place[], typed: string): Place[] {
  const q = typed.trim().toLowerCase();
  if (!q) return [];
  const starts = (p: Place) => p.label.toLowerCase().split(/\s+/).some((word, i, all) => word.startsWith(q) || all.slice(i).join(" ").startsWith(q));
  const first = places.filter(starts);
  return q.length < 2 ? first : [...first, ...places.filter((p) => !first.includes(p) && p.label.toLowerCase().includes(q))];
}
