import { sameValue } from "./detail";
import { finds } from "./picker";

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

const sayValue = <T,>(field: SettingField<T>, all: T) => (field.say ? field.say(all[field.id] as never, all) : plainSay(all[field.id]));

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
  /** What the search looks through: each setting, and other words for it. */
  settings?: { id: string; label: string; words?: string }[];
}

export interface SettingsGroupOf {
  title: string;
  items: SettingsItem[];
}

export interface FoundSetting {
  item: SettingsItem;
  setting?: { id: string; label: string };
}

/** Sections and settings with every word that was typed, in the order they are listed. */
export function findSettings(groups: SettingsGroupOf[], text: string): FoundSetting[] {
  return groups.flatMap((g) => g.items).flatMap((item) => {
    const own: FoundSetting[] = finds({ id: item.id, name: item.label }, text) ? [{ item }] : [];
    const inside = (item.settings ?? []).filter((s) => finds({ id: s.id, name: s.label, words: s.words }, text));
    return [...own, ...inside.map((setting) => ({ item, setting }))];
  });
}
