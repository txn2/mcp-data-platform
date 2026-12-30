import type { Budget, EntryPerson, EntryValue, Log, LogEntry, Logged, LogTarget } from "@/api/portal/hooks/logs";
import { plural } from "@/lib/values";

// What is recorded, in the words the pages share (#3712, #3713).

export const TARGET_WORDS: Record<LogTarget, { one: string; many: string }> = {
  project: { one: "project", many: "Projects" },
  epic: { one: "epic", many: "Epics" },
  work_item: { one: "work item", many: "Work items" },
};

export const sayEntries = (n: number) => plural(n, "entry", "entries");

/** What the fields of a log add up to: "5h 15m", "185.00 USD and 60.50 EUR", or how many entries where nothing adds up. */
export const sayTotals = ({ totals, count }: Pick<Logged, "totals" | "count">) => (totals.length > 0 ? totals.map((t) => t.text).join(" · ") : sayEntries(count));

export const budgetIn = (logged: Logged[] = []): Budget | undefined => logged.find((l) => l.budget)?.budget;

export const isOver = (b: Budget) => b.over !== undefined;

/** "3h over", "2h left" */
export const sayRest = (b: Budget): string => (b.over ? `${b.over.text} over` : `${b.left?.text ?? b.budget.text} left`);

/** "5h of 2h, 3h over" */
export const sayBudget = (b: Budget): string => `${b.used.text} of ${b.budget.text}, ${sayRest(b)}`;

/** The one line of a card or a narrow row: the budget, else what is recorded. "" where there is neither. */
export function sayLogged(logged: Logged[] = []): string {
  const budget = budgetIn(logged);
  if (budget) return sayBudget(budget);
  return logged.filter((l) => l.count > 0).map((l) => (logged.length > 1 ? `${l.label}: ${sayTotals(l)}` : sayTotals(l))).join(", ");
}

/** Somebody who left the portal has no name there: the address says who it was. */
export const nameOf = (p: EntryPerson) => p.name || p.email || "Unknown";

export const isMine = (p: EntryPerson, me: string) => p.email.toLowerCase() === me.toLowerCase();

/** "1h 30m · Build", as one text. */
export const sayValues = (values: EntryValue[]) => values.map((v) => v.text).join(" · ");

/** What an entry is called in a message: its first figure, else its log. */
export const sayEntry = (e: LogEntry) => e.values.find((v) => ["duration", "number", "whole_number", "money"].includes(v.type))?.text ?? e.log_label;

/** Whether entries of a log are recorded on such a thing of a project. */
export const isLogged = (log: Log, kind: LogTarget, project: string) => log.on.includes(kind) && (log.every_project || !log.projects || log.projects.includes(project));
