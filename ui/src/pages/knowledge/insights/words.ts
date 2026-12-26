import { plural } from "@/lib/values";
import type { InsightKind, InsightStatus, Sureness } from "@/api/portal/hooks/insights";
import type { Option } from "@/components/ui/choice-field";

// What the insight pages call things. One place, so that a filter, a column
// and a form never name the same thing differently.

export const STATUS: Record<InsightStatus, { word: string; help: string }> = {
  waiting: { word: "Waiting for approval", help: "Nobody has reviewed it yet" },
  approved: { word: "Approved", help: "A reviewer agrees. It is not written into a page or the catalog yet" },
  applied: { word: "Applied", help: "It is written into a page or the catalog" },
  declined: { word: "Declined", help: "A reviewer did not agree. The reason is with it" },
  outdated: { word: "Outdated", help: "Something newer replaced it" },
};

export const KIND: Record<InsightKind, { word: string; help: string }> = {
  correction: { word: "Correction", help: "A mistake in the data or in its description" },
  business_context: { word: "Business context", help: "A definition or the reason behind a rule" },
  data_quality: { word: "Data quality", help: "Numbers that are missing, late or wrong" },
  usage_guidance: { word: "How to use it", help: "Which table or column to use, and how to use it" },
  relationship: { word: "Connection", help: "How two tables belong together" },
  enhancement: { word: "Suggestion", help: "An idea to improve the data" },
  general: { word: "General", help: "Anything else" },
};

export const SURE: Record<Sureness, { word: string; help: string }> = {
  high: { word: "High", help: "Whoever found it had no doubt" },
  medium: { word: "Medium", help: "Probably right" },
  low: { word: "Low", help: "A guess worth checking" },
};

type Words = Record<string, { word: string; help: string }>;

export const wordOf = (words: Words, value: string): string => words[value]?.word ?? value;

/** Choices of a filter, with what each means. */
export const explained = (words: Words, choices: { value: string; label?: string; count?: number }[]) =>
  choices.map((c) => ({ ...c, label: wordOf(words, c.value), help: words[c.value]?.help }));

export const KINDS: Option<InsightKind>[] = (Object.keys(KIND) as InsightKind[]).map((value) => ({ value, label: KIND[value].word, help: KIND[value].help }));

/** What a change proposed with an insight would do. */
const SUGGESTED: Record<string, string> = {
  update_description: "Change the description",
  add_tag: "Add a tag",
  remove_tag: "Take off a tag",
  delete_tag: "Delete the tag",
  add_glossary_term: "Add a term",
  flag_quality_issue: "Note a problem with the data",
  raise_incident: "Note a problem with the data",
  resolve_incident: "Close a noted problem",
  add_documentation: "Add a link",
  add_curated_query: "Keep a query as an example",
  add_context_document: "Add a note",
  update_context_document: "Change a note",
  remove_context_document: "Take away a note",
  set_structured_property: "Add a fact",
  set_custom_property: "Add a fact",
  remove_structured_property: "Take away a fact",
  remove_custom_property: "Take away a fact",
  add_prompt: "Add a prompt",
};

export const saySuggested = (action: string): string => SUGGESTED[action] ?? "Another change";

const DAY = 86_400_000;
/** From here on, waiting is too long. */
export const LONG_WAIT = 30;

export const daysSince = (at: string, now = Date.now()): number => Math.max(0, Math.floor((now - new Date(at).getTime()) / DAY));

export function sayWait(at: string, now?: number): string {
  const days = daysSince(at, now);
  return days === 0 ? "less than a day" : plural(days, "day");
}

/** A sentence shortened for a message or a button. */
export const short = (text: string, length = 60): string => ([...text].length > length ? `${[...text].slice(0, length - 1).join("").replace(/\s+\S*$/, "")}…` : text);
