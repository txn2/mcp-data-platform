import { plural } from "@/lib/values";
import type { InsightKind, InsightStatus, Sureness } from "@/api/portal/hooks/insights";
import type { Option } from "@/components/ui/choice-field";

// What the insight pages call things. One place, so that a filter, a column
// and a form never name the same thing differently.

export const STATUS: Record<InsightStatus, { word: string; help: string }> = {
  waiting: { word: "Waiting for approval", help: "Not reviewed yet" },
  approved: { word: "Approved", help: "Approved, but not yet added to a page or the catalog" },
  applied: { word: "Applied", help: "Added to a page or the catalog" },
  declined: { word: "Declined", help: "Declined by a reviewer" },
  outdated: { word: "Outdated", help: "Replaced or no longer correct" },
};

export const KIND: Record<InsightKind, { word: string; help: string }> = {
  correction: { word: "Correction", help: "An error in the data or its description" },
  business_context: { word: "Business context", help: "A definition or business rule" },
  data_quality: { word: "Data quality", help: "Missing, late or incorrect data" },
  usage_guidance: { word: "Usage", help: "Which table or column to use, and how" },
  relationship: { word: "Connection", help: "How two tables are related" },
  enhancement: { word: "Suggestion", help: "An idea to improve the data" },
  general: { word: "General", help: "Anything else" },
};

export const SURE: Record<Sureness, { word: string; help: string }> = {
  high: { word: "High", help: "Confirmed by the source" },
  medium: { word: "Medium", help: "Probably correct" },
  low: { word: "Low", help: "Needs to be checked" },
};

type Words = Record<string, { word: string; help: string }>;

export const wordOf = (words: Words, value: string): string => words[value]?.word ?? value;

/** Choices of a filter, with what each means. */
export const explained = (words: Words, choices: { value: string; label?: string; count?: number }[]) =>
  choices.map((c) => ({ ...c, label: wordOf(words, c.value), help: words[c.value]?.help }));

export const KINDS: Option<InsightKind>[] = (Object.keys(KIND) as InsightKind[]).map((value) => ({ value, label: KIND[value].word, help: KIND[value].help }));

/** What a change proposed with an insight would do. */
const SUGGESTED: Record<string, string> = {
  update_description: "Edit the description",
  add_tag: "Add a tag",
  remove_tag: "Remove a tag",
  delete_tag: "Delete the tag",
  add_glossary_term: "Add a term",
  flag_quality_issue: "Report a data problem",
  raise_incident: "Report a data problem",
  resolve_incident: "Close a data problem",
  add_documentation: "Add a link",
  add_curated_query: "Add an example query",
  add_context_document: "Add a note",
  update_context_document: "Edit a note",
  remove_context_document: "Remove a note",
  set_structured_property: "Add a fact",
  set_custom_property: "Add a fact",
  remove_structured_property: "Remove a fact",
  remove_custom_property: "Remove a fact",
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
