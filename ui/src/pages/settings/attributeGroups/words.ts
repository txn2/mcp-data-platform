import type { CatalogGroup } from "@/api/admin/hooks/attributeGroups";
import { ATTRIBUTE_KINDS, type AttributeDefinition, type AttributeKind, type AttributeType } from "@/api/portal/hooks/attributes";
import { KINDS } from "@/components/attributes/attributeFormat";
import { finds } from "@/lib/picker";
import { plural } from "@/lib/values";

// How groups and their attributes read in Settings (#3519).

export const TYPES: { value: AttributeType; label: string; help: string }[] = [
  { value: "text", label: "Text", help: "One line." },
  { value: "long_text", label: "Long text", help: "Several lines." },
  { value: "whole_number", label: "Whole number", help: "Such as 40." },
  { value: "number", label: "Number", help: "Such as 12.5." },
  { value: "money", label: "Money", help: "An amount with its currency." },
  { value: "duration", label: "Duration", help: "A length of time, such as 1h 30m." },
  { value: "yes_no", label: "Yes or no", help: "People choose Yes or No." },
  { value: "date", label: "Date", help: "A calendar date." },
  { value: "choice", label: "Choice", help: "People choose from a list of options." },
  { value: "email", label: "Email", help: "An email address." },
  { value: "phone", label: "Phone", help: "A phone number with the country code." },
  { value: "link", label: "Link", help: "A web address." },
  { value: "person", label: "Person", help: "Someone with an account in this portal." },
  { value: "connection", label: "Connection", help: "A connection the person can use." },
];

export const typeOf = (type: AttributeType) => TYPES.find((t) => t.value === type)!;

export const CURRENCIES = ["USD US dollar", "EUR Euro", "GBP British pound", "CAD Canadian dollar", "MXN Mexican peso", "AUD Australian dollar", "NZD New Zealand dollar", "CHF Swiss franc", "JPY Japanese yen", "CNY Chinese yuan", "SEK Swedish krona", "NOK Norwegian krone", "DKK Danish krone", "PLN Polish zloty", "CZK Czech koruna", "INR Indian rupee", "SGD Singapore dollar", "KRW South Korean won", "BRL Brazilian real", "ZAR South African rand"].map((c) => ({ id: c.slice(0, 3), name: c }));

export const VISIBILITY = [
  { value: "readers", label: "Everyone who can see the item" },
  { value: "managers", label: "Only people who manage it", help: "On a project: its Leads and administrators." },
] as const;

/** Kinds whose plain noun says too little beside others. */
const FULL: Partial<Record<AttributeKind, string>> = { resource_folder: "resource folders", knowledge_page: "knowledge pages" };
const manyOf = (kind: AttributeKind) => FULL[kind] ?? KINDS[kind].nouns;

/** "a, b and c" */
export const listed = (words: string[]): string => (words.length < 2 ? (words[0] ?? "") : `${words.slice(0, -1).join(", ")} and ${words[words.length - 1]}`);

/** "1 project", "14 projects", and "14 items" where a group is on several kinds of work. */
export function held(n: number, kinds: AttributeKind[]): string {
  const only = kinds.length === 1 ? KINDS[kinds[0]!] : undefined;
  return plural(n, only?.noun ?? "item", only?.nouns ?? "items");
}

/** The kinds a group can be on every one of, and the setting that says so. */
export const EVERY = { project: "on_every_project", epic: "on_every_epic", work_item: "on_every_work_item" } as const;
const isEvery = (k: AttributeKind): k is keyof typeof EVERY => k in EVERY;
const isWork = (k: AttributeKind) => k === "epic" || k === "work_item";

/** What carries a group: "Every project and epic, sites that add it, and work items of projects that turn it on". */
export function sayWhere(g: Pick<CatalogGroup, "kinds" | (typeof EVERY)[keyof typeof EVERY]>): string {
  const every = g.kinds.filter((k) => isEvery(k) && g[EVERY[k]]);
  const rest = g.kinds.filter((k) => !every.includes(k));
  const added = rest.filter((k) => !isWork(k)).map(manyOf);
  const turned = rest.filter(isWork).map(manyOf);
  const parts = [
    every.length > 0 && `every ${listed(every.map((k) => KINDS[k].noun))}`,
    added.length > 0 && (every.length > 0 ? `${listed(added)} that add it` : `can be added to ${listed(added)}`),
    turned.length > 0 && `${listed(turned)} of projects that turn it on`,
  ].filter((p): p is string => Boolean(p));
  const said = parts.length < 2 ? (parts[0] ?? "") : `${parts.slice(0, -1).join(", ")}, and ${parts[parts.length - 1]}`;
  return said.charAt(0).toUpperCase() + said.slice(1);
}

const FEW = 6;

/** The options of a choice in one line. */
export function sayOptions(a: Pick<AttributeDefinition, "options">): string {
  const options = a.options ?? [];
  const offered = options.filter((o) => !o.retired).map((o) => o.label);
  const retired = options.length - offered.length;
  return offered.slice(0, FEW).join(", ") + (offered.length > FEW ? ` and ${offered.length - FEW} more` : "") + (retired ? `. ${retired} retired` : "");
}

const wordsOf = (a: AttributeDefinition) => [a.help, ...(a.options ?? []).flatMap((o) => [o.label, ...o.aliases])].join(" ");

/** The attributes that fit, or all of them where the group itself does. Null where nothing in it fits. */
export function found(g: CatalogGroup, text: string): AttributeDefinition[] | null {
  if (!text.trim() || finds({ id: g.key, name: g.label, words: g.description }, text)) return g.attributes;
  const fits = g.attributes.filter((a) => finds({ id: a.key, name: a.label, words: wordsOf(a) }, text));
  return fits.length ? fits : null;
}

export const usesOf = (g: CatalogGroup): number => Object.values(g.uses ?? {}).reduce((sum, n) => sum + n, 0);

export const inOrder = (kinds: AttributeKind[]) => ATTRIBUTE_KINDS.filter((k) => kinds.includes(k));

/** The keys with one of them put where another one is. */
export function moved(keys: string[], key: string, to: number): string[] {
  const rest = keys.filter((k) => k !== key);
  return [...rest.slice(0, to), key, ...rest.slice(to)];
}

/** What deleting a group would lose, or why it cannot be deleted. */
export function sayDelete(g: CatalogGroup): { can: boolean; title: string; text: string } {
  const filled = g.attributes.filter((a) => a.uses);
  const names = (all: AttributeDefinition[], most: number) => (all.length > most ? `${all.slice(0, most).map((a) => `“${a.label}”`).join(", ")} and ${all.length - most} more` : listed(all.map((a) => `“${a.label}”`)));
  if (filled.length) {
    const most = Math.max(...filled.map((a) => a.uses!));
    const text = `${names(filled, 3)} ${filled.length === 1 ? "is" : "are"} filled in on ${held(most, g.kinds)}${filled.length > 1 ? " or fewer" : ""}. Only an unused group can be deleted. To stop its use, retire its attributes.`;
    return { can: false, title: `${g.label} is in use`, text };
  }
  if (usesOf(g)) return { can: false, title: `${g.label} is in use`, text: `It was added to ${held(usesOf(g), g.kinds)}, although it has no values. Remove it there first.` };
  const one = g.attributes.length === 1;
  const goes = g.attributes.length ? `Its ${one ? "attribute" : `${g.attributes.length} attributes`}, ${names(g.attributes, 4)}, ${one ? "is" : "are"} also deleted. ${one ? "It has" : "They have"} no values.` : "It has no attributes.";
  return { can: true, title: `Delete ${g.label}?`, text: `${goes} This cannot be undone.` };
}
