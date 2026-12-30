import type { Log } from "@/api/portal/hooks/logs";
import { newEntry, type Draft } from "@/components/attributes/attributeDraft";

// The log a person recorded in last, and what they chose in each: the form
// starts with it. Only choices are kept, never a figure, a note or a text, and
// signing out forgets them with the drafts (lib/forgetDrafts).

const KEY = "portal-draft:log-choices";

interface Kept {
  log?: string;
  choices?: Record<string, Record<string, string>>;
}

function read(): Kept {
  try {
    const kept: unknown = JSON.parse(localStorage.getItem(KEY) ?? "{}");
    return kept && typeof kept === "object" ? kept : {};
  } catch {
    return {};
  }
}

const isChoice = (f: Log["fields"][number]) => f.type === "choice" && !f.multiple;

export const lastLog = (): string | undefined => read().log;

/** The choices to start with: those that are still offered. */
export function lastChoices(log: Log): Draft {
  const kept = read().choices?.[log.key] ?? {};
  const offered = log.fields.filter((f) => isChoice(f) && f.options?.some((o) => !o.retired && o.key === kept[f.key]));
  return Object.fromEntries(offered.map((f) => [f.key, [newEntry("", kept[f.key])]]));
}

export function keepChoices(log: Log, draft: Draft): void {
  const chosen = Object.fromEntries(log.fields.filter(isChoice).map((f) => [f.key, draft[f.key]?.[0]?.text ?? ""]));
  try {
    localStorage.setItem(KEY, JSON.stringify({ log: log.key, choices: { ...read().choices, [log.key]: chosen } }));
  } catch {
    // Without storage the form starts empty.
  }
}
