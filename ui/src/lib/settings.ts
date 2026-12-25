import { sameValue } from "./detail";
import { finds, plain } from "./picker";

// What a page of settings knows without drawing it (#3276): what changed, how
// that is said, and which setting somebody is looking for.

/** One setting, and how its value reads in a sentence: "on", "20 or more", "nobody". */
export interface SettingField<T> {
  id: keyof T & string;
  label: string;
  say?: (value: never, all: T) => string;
  /** Never said, only that there is a new one. */
  secret?: boolean;
}

export interface Change {
  id: string;
  label: string;
  /** Left out where the old value cannot be shown. */
  was?: string;
  now: string;
}

const plainSay = (value: unknown): string => {
  if (typeof value === "boolean") return value ? "on" : "off";
  if (Array.isArray(value)) return value.length ? value.join(", ") : "empty";
  return value === null || value === undefined || value === "" ? "empty" : String(value);
};

/** The value of a setting in a sentence. A secret is only said to be new. */
export const sayValue = <T,>(field: SettingField<T>, all: T) => {
  if (field.secret) return "a new one";
  return field.say ? field.say(all[field.id] as never, all) : plainSay(all[field.id]);
};

/** What differs from the saved values, in the order the settings are listed. */
export function changesOf<T>(fields: SettingField<T>[], was: T, now: T): Change[] {
  return fields
    .filter((f) => !sameValue(was[f.id], now[f.id]))
    .map((f) => (f.secret ? { id: f.id, label: f.label, now: "A new one" } : { id: f.id, label: f.label, was: sayValue(f, was), now: sayValue(f, now) }));
}

const NAMED = 2;

/** "Port, Sender name and 3 more". */
export function sayNames(names: string[]): string {
  const rest = names.length - NAMED;
  return names.slice(0, NAMED).join(", ") + (rest > 0 ? ` and ${rest} more` : "");
}

/** Something a save would do to many people, or that cannot be taken back. */
export interface Risk {
  /** A question: "Turn off email?" */
  title: string;
  /** Whom it affects, and how many. */
  text: string;
  /** What the button says: "Turn it off". */
  act: string;
}

export interface SettingsItem {
  id: string;
  label: string;
  /** What is wrong there now. */
  trouble?: string;
  /** It opens another page. */
  elsewhere?: boolean;
  /** Other words that find it. */
  words?: string;
  /** What the search looks through. */
  settings?: SearchedSetting[];
}

export interface SearchedSetting {
  id: string;
  label: string;
  /** Other words for it. */
  words?: string;
  /** The way to it, for one that is not on the page until something is chosen or opened. */
  way?: string;
}

export interface SettingsGroupOf {
  title: string;
  items: SettingsItem[];
}

export interface FoundSetting {
  item: SettingsItem;
  setting?: SearchedSetting;
}

/** How well it fits: a whole name first, then a name, then only another word for it. */
function rank({ item, setting }: FoundSetting, text: string): number {
  const label = setting?.label ?? item.label;
  if (plain(label) === plain(text)) return setting ? 2 : 0;
  if (finds({ id: "", name: label }, text)) return setting ? 3 : 1;
  return setting ? 4 : 3.5;
}

/** Sections and settings with every word that was typed, the closest first. */
export function findSettings(groups: SettingsGroupOf[], text: string): FoundSetting[] {
  const found = groups.flatMap((g) => g.items).flatMap((item) => {
    const own: FoundSetting[] = finds({ id: item.id, name: item.label, words: item.words }, text) ? [{ item }] : [];
    const inside = (item.settings ?? []).filter((s) => finds({ id: s.id, name: s.label, words: s.words }, text));
    return [...own, ...inside.map((setting) => ({ item, setting }))];
  });
  return found.map((f, at) => ({ f, at, rank: rank(f, text) })).sort((a, b) => a.rank - b.rank || a.at - b.at).map((x) => x.f);
}
