import type { ResolvedPortal } from "@/lib/portalAccess";
import { DEFAULTS, WIDGETS, type Placed, type Setting, type Settings, type SettingValue, type WidgetSpec, type Width } from "../widgets/contract";
import { COLUMNS } from "./place";

/** What can be done with an arrangement of Home. Every function answers a new list and changes none. */

export interface Item extends Placed {
  /** Tells two widgets of one kind apart while the page is open. It is not saved. */
  id: string;
}

export const MOST = 24;

const SPECS = Object.fromEntries(WIDGETS.map((w) => [w.kind, w]));
export const specOf = (kind: string): WidgetSpec | undefined => SPECS[kind];

const freeId = (kind: string, taken: { id: string }[]): string => {
  for (let n = 1; ; n++) if (!taken.some((it) => it.id === `${kind}-${n}`)) return `${kind}-${n}`;
};

/** Gives each widget an id, its kind and which one of that kind it is, unless it has one already. */
export const named = (list: (Placed & { id?: string })[]): Item[] =>
  list.reduce<Item[]>((all, w) => [...all, { ...w, id: w.id ?? freeId(w.kind, [...all, ...list.flatMap(({ id }) => (id ? [{ id }] : []))]) }], []);

export const defaultsFor = (external: boolean): Item[] => named(external ? DEFAULTS.external : DEFAULTS.member);

/** What is sent to the server: no ids, and settings only where there are some. */
export const plain = (items: Item[]): Placed[] =>
  items.map(({ kind, column, width, settings = {} }) => ({ kind, column, width, ...(Object.keys(settings).length > 0 && { settings }) }));

const sorted = (s: Settings = {}) => Object.entries(s).sort(([a], [b]) => (a < b ? -1 : 1));
export const same = (a: Item[], b: Item[]): boolean => {
  const text = (l: Item[]) => JSON.stringify(plain(l).map((w) => [w.kind, w.column, w.width, sorted(w.settings)]));
  return text(a) === text(b);
};

/** Every setting of a widget, the default where the person chose none. */
export const settingsOf = (item: Placed): Settings =>
  ({ ...Object.fromEntries((specOf(item.kind)?.settings ?? []).map((s) => [s.key, s.default])), ...item.settings });

const equals = (a: SettingValue, b: SettingValue): boolean =>
  Array.isArray(a) && Array.isArray(b) ? a.length === b.length && a.every((v) => b.includes(v)) : a === b;

const only = (items: Item[], id: string, change: (item: Item) => Item): Item[] => items.map((it) => (it.id === id ? change(it) : it));

/** A setting that equals its default is not kept, so it follows a later default. */
export function withSetting(items: Item[], id: string, key: string, value: SettingValue): Item[] {
  return only(items, id, (it) => {
    const { [key]: _, ...rest } = it.settings ?? {};
    const standard = specOf(it.kind)?.settings.find((s) => s.key === key)?.default;
    return { ...it, settings: standard !== undefined && equals(standard, value) ? rest : { ...rest, [key]: value } };
  });
}

/** A wider widget begins further left where it would not fit. */
export const withWidth = (items: Item[], id: string, width: Width): Item[] =>
  only(items, id, (it) => ({ ...it, width, column: Math.min(it.column, COLUMNS - width) }));

/** The width a widget is reset to: the one it has on the person's default Home, or else its own. */
const usualWidth = (kind: string, defaults: Item[]): Width => defaults.find((it) => it.kind === kind)?.width ?? specOf(kind)?.width ?? 2;

export const isChanged = (item: Item, defaults: Item[]): boolean =>
  Object.keys(item.settings ?? {}).length > 0 || item.width !== usualWidth(item.kind, defaults);

export const resetOne = (items: Item[], id: string, defaults: Item[]): Item[] => {
  const kind = items.find((it) => it.id === id)?.kind ?? "";
  return only(withWidth(items, id, usualWidth(kind, defaults)), id, (it) => ({ ...it, settings: {} }));
};

export const without = (items: Item[], id: string): Item[] => items.filter((it) => it.id !== id);

export function added(items: Item[], kind: string, column: number): Item[] {
  return [...items, { id: freeId(kind, items), kind, column, width: specOf(kind)?.width ?? 2 }];
}

/**
 * Puts widgets that were moved among those in sight back into the whole list.
 * One that is not in sight keeps its place: the person may not have its section
 * now, or it is empty and hidden.
 */
export function merged(all: Item[], sight: Item[]): Item[] {
  const next = [...sight];
  const seen = new Set(sight.map((it) => it.id));
  const out = all.map((it) => (seen.has(it.id) ? next.shift()! : it));
  return [...out, ...next];
}

/** One place up or down among the widgets in sight. */
export function stepped(all: Item[], sight: Item[], id: string, by: -1 | 1): Item[] {
  const from = sight.findIndex((it) => it.id === id);
  const to = from + by;
  if (from < 0 || to < 0 || to >= sight.length) return all;
  const next = [...sight];
  next.splice(to, 0, ...next.splice(from, 1));
  return merged(all, next);
}

const AREAS: Record<string, (p: ResolvedPortal) => boolean> = {
  "": () => true,
  projects: (p) => !p.external,
  assets: (p) => p.assets === "own" && !p.external,
  prompts: (p) => p.prompts,
  automations: (p) => p.automations,
  sites: (p) => p.sites,
  knowledge: (p) => p.knowledge !== "none",
  resources: (p) => p.resources !== "none",
};

/** Whether a person has the widget: their persona opens its section. */
export function allowed(kind: string, portal: ResolvedPortal): boolean {
  const spec = specOf(kind);
  if (!spec || (portal.external && !spec.external)) return false;
  return AREAS[spec.area]?.(portal) ?? false;
}

/** The kinds of item a person can have, by the section each belongs to. */
const KIND_AREAS: Record<string, string> = { project: "projects", page: "knowledge", prompt: "prompts", automation: "automations", application: "automations", site: "sites" };

/** The choices of a setting that a person is offered. */
export function choicesFor(setting: Setting, portal: ResolvedPortal) {
  if (setting.type !== "kinds") return setting.choices ?? [];
  return (setting.choices ?? []).filter((c) => (portal.external ? c.external : AREAS[KIND_AREAS[String(c.value)] ?? ""]!(portal)));
}

/** What the title says besides the name: each choice that differs from the default. The project is named by the page. */
export function choicesInTitle(item: Placed): string[] {
  return ["show", "type", "status"].flatMap((key) => {
    const value = item.settings?.[key];
    const choice = value === undefined ? undefined : specOf(item.kind)?.settings.find((s) => s.key === key)?.choices?.find((c) => c.value === value);
    return choice ? [choice.short ?? choice.label] : [];
  });
}
