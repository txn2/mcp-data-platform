import type { AttributeInput, OptionInput } from "@/api/admin/hooks/attributeGroups";
import type { AttributeOption } from "@/api/portal/hooks/attributes";

// The options of a choice while they are edited (#3519).

export interface OptionDraft {
  id: string;
  /** Left out until it is saved. */
  key?: string;
  label: string;
  /** Other spellings, as they are typed: with commas between them. */
  also: string;
  retired: boolean;
  /** How many items have it. */
  uses: number;
  /** The key of the saved option it becomes with this save. */
  into?: string;
}

export const MOST_OPTIONS = 200;
const LONGEST = 80;

let made = 0;
export const newOption = (): OptionDraft => ({ id: `new-${++made}`, label: "", also: "", retired: false, uses: 0 });

export const draftsOf = (options: AttributeOption[] = []): OptionDraft[] => options.map((o) => ({ id: o.key, key: o.key, label: o.label, also: o.aliases.join(", "), retired: Boolean(o.retired), uses: o.uses ?? 0 }));

const spellings = (also: string) => also.split(",").map((s) => s.trim()).filter(Boolean);

/** Letters and numbers only: "In progress" and "in-progress" are the same word. */
const bare = (text: string) => text.toLowerCase().replace(/[^\p{L}\p{N}]/gu, "");
const isBlank = (o: OptionDraft) => !o.key && !o.label.trim() && !o.also.trim();

/** What is wrong with each option, by its id. An empty new one is left out when it is saved. */
export function optionProblems(options: OptionDraft[]): Record<string, string> {
  const problems: Record<string, string> = {};
  const seen = new Map<string, string>();
  for (const o of options.filter((x) => !isBlank(x))) {
    if (!bare(o.label)) problems[o.id] = "This option needs a name with a letter or number.";
    else if ([...o.label.trim()].length > LONGEST) problems[o.id] = `The name of an option can have up to ${LONGEST} characters.`;
    for (const s of [o.label, ...spellings(o.also)]) {
      const at = seen.get(bare(s));
      if (bare(s) && at !== undefined && at !== o.id) problems[o.id] ??= `“${s.trim().slice(0, 60)}” is on two options. Remove it from one of them.`;
      seen.set(bare(s), o.id);
    }
  }
  return problems;
}

/** Nobody could choose anything. */
export const noneOffered = (options: OptionDraft[]) => !options.some((o) => !o.retired && !o.into && o.label.trim());

export function optionsInput(options: OptionDraft[]): Pick<AttributeInput, "options" | "merge"> {
  const kept = options.filter((o) => !isBlank(o));
  const merge = kept.filter((o) => o.key && o.into).map((o) => ({ from: o.key!, into: o.into! }));
  const input = kept.map((o): OptionInput => ({ ...(o.key ? { key: o.key } : {}), label: o.label.trim(), aliases: spellings(o.also), retired: o.retired }));
  return { options: input, ...(merge.length ? { merge } : {}) };
}

/** What a save does to work that is filled in already, one sentence each. */
export function sayLosses(options: OptionDraft[], saved: AttributeOption[], held: (n: number) => string): string[] {
  const nameOf = (key: string) => options.find((o) => o.key === key)?.label ?? key;
  const merged = options.filter((o) => o.into).map((o) => `“${o.label}” becomes “${nameOf(o.into!)}”${o.uses ? ` on ${held(o.uses)}` : ""}. This cannot be undone.`);
  const retired = options.filter((o) => !o.into && o.retired && o.uses && !saved.find((s) => s.key === o.key)?.retired).map((o) => `${held(o.uses)} ${o.uses === 1 ? "keeps" : "keep"} “${o.label}”. Nobody can choose it any more.`);
  return [...merged, ...retired];
}
