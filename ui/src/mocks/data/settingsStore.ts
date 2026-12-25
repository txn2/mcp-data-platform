import { MOCK_ME } from "./accessPeople";

// What the sections of Settings hold (#3502), as the server answers them: the
// values, where each comes from, the version, and the figures beside the form.
// A word after `?mock=` in the page's address shows a state that is rare:
// "nobody", "fresh", "clash", "refused", and what a section has of its own.

const HOUR = 3_600_000;
export const hoursAgo = (n: number) => new Date(Date.now() - n * HOUR).toISOString();
export const daysAgo = (n: number) => hoursAgo(n * 24);

export const mockSays = (word: string) => (new URLSearchParams(window.location.search).get("mock") ?? "").split(",").includes(word);

export type Values = Record<string, unknown>;

export interface MockSection {
  id: string;
  name: string;
  /** Its own route, after /admin. Left out for one that is not saved as a whole. */
  path?: string;
  /** What is saved here. */
  saved: Values;
  /** What applies to what is not. */
  usual?: Values;
  /** The values of `usual` that the configuration file sets. */
  configured?: string[];
  /** What the answer has besides, such as whether a password is stored. */
  more?: () => Values;
  facts?: () => unknown;
  versions?: () => Record<string, unknown>;
  also_told?: string;
  attention?: () => string;
  why_not?: () => string;
  /** The reason that a save is refused. */
  refuse?: (body: Values) => string | undefined;
  /** What a save changes elsewhere, and what is kept of it. */
  keep?: (body: Values) => Values;
  /** What somebody else saved meanwhile, for the state "clash". */
  other?: Values;
  version: number;
  changed_by?: string;
  changed_at?: string;
}

const NO_DATABASE = "Nothing here can be changed. This platform has no database to save settings in. Whoever installed the platform can add one. After a restart, the settings can be changed.";
export const FIXED = "This list comes from the platform and its configuration file. It cannot be changed here.";

const noDatabase = () => localStorage.getItem("mock-persona") === "no-database";

const sections = new Map<string, MockSection>();

export function mockSection(s: Omit<MockSection, "version"> & { version?: number }): MockSection {
  const made: MockSection = { version: 7, changed_by: "lisa.chang@example.com", changed_at: daysAgo(15), ...s };
  sections.set(s.id, made);
  return made;
}

/** Whether nothing was ever saved. */
export const unset = () => noDatabase() || mockSays("fresh");

const fresh = (s: MockSection) => unset() || s.version === 0;

/** The values in force. */
export function valuesOf(s: MockSection): Values {
  const values = { ...s.usual, ...(fresh(s) ? {} : s.saved), ...s.more?.() };
  return mockSays("nobody") && "recipients" in values ? { ...values, recipients: { people: [], personas: [], channels: [] } } : values;
}

const sourceOf = (s: MockSection, key: string) => (!fresh(s) && key in s.saved ? "settings" : s.configured?.includes(key) ? "config" : "default");

function summary(s: MockSection) {
  const why_not = noDatabase() ? NO_DATABASE : s.why_not?.();
  const by = fresh(s) ? {} : { changed_by: s.changed_by, changed_at: s.changed_at };
  return { id: s.id, name: s.name, version: String(fresh(s) ? 0 : s.version), ...by, can_save: !why_not, ...(why_not ? { why_not } : {}) };
}

export const listedSections = () => {
  const all = [...sections.values()].map((s) => ({ ...summary(s), attention: noDatabase() ? "" : (s.attention?.() ?? "") }));
  return { sections: all, need_attention: all.filter((s) => s.attention).length };
};

export function sectionView(id: string) {
  const s = sections.get(id);
  if (!s) return undefined;
  const settings = valuesOf(s);
  const failed = mockSays("nofacts");
  return {
    ...summary(s),
    settings,
    sources: Object.fromEntries(Object.keys({ ...s.usual, ...s.saved }).map((k) => [k, sourceOf(s, k)])),
    usual: Object.fromEntries(Object.entries(s.usual ?? {}).map(([k, value]) => [k, { value, source: s.configured?.includes(k) ? "config" : "default" }])),
    ...(s.versions ? { versions: s.versions() } : {}),
    attention: noDatabase() ? "" : (s.attention?.() ?? ""),
    ...(s.also_told ? { also_told: s.also_told } : {}),
    facts: failed ? null : s.facts?.(),
    ...(failed ? { facts_failed: true } : {}),
  };
}

export const sectionsWithRoute = () => [...sections.values()].filter((s) => s.path);

/** Somebody else saves first, once, for the state "clash". */
const clashed = new Set<string>();
export function meanwhile(s: MockSection) {
  if (!mockSays("clash") || clashed.has(s.id)) return;
  clashed.add(s.id);
  store(s, s.other ?? {}, "lisa.chang@example.com");
}

export function store(s: MockSection, values: Values, by = MOCK_ME) {
  s.saved = { ...s.saved, ...(s.keep?.(values) ?? values) };
  s.version++;
  s.changed_by = by;
  s.changed_at = new Date().toISOString();
}
