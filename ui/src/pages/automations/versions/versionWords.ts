import type { ChangedPart, SavedVersion } from "@/api/automations/versions";
import { capital, listed } from "@/lib/scheduleWords";
import { plural } from "@/lib/values";

// What the pages say about a saved version.

const PART: Record<ChangedPart, string> = { code: "the code", form: "the values for a run", name: "the name", description: "the description", category: "the category", tags: "the tags" };

const some = (list: string[] = []) => listed(list.map((n) => `“${n}”`));

function sayForm({ new: fresh = [], changed = [], gone = [] }: SavedVersion["form"]): string[] {
  return [
    fresh.length > 0 && `${some(fresh)} ${fresh.length === 1 ? "is" : "are"} asked now`,
    changed.length > 0 && `${some(changed)} ${changed.length === 1 ? "is" : "are"} asked differently`,
    gone.length > 0 && `${some(gone)} ${gone.length === 1 ? "is" : "are"} not asked any more`,
  ].filter((part) => part !== false);
}

/** What is different, from what the server compared. */
export function sayParts({ changed = [], form }: Pick<SavedVersion, "changed" | "form">): string {
  const asked = sayForm(form);
  const parts = changed.filter((c) => c !== "form" || asked.length === 0).map((c) => PART[c]);
  const first = parts.length > 0 ? `${capital(listed(parts))} ${parts.length === 1 && !/s$/.test(parts[0]!) ? "was" : "were"} changed` : "";
  return [first, ...asked].filter(Boolean).join(". ");
}

/** What the person said about it, or what is different. */
export function sayChange(v: SavedVersion): string {
  if (v.change_summary) return v.change_summary;
  if (v.previous === 0) return "It was created.";
  return `${sayParts(v) || "Nothing is different"}.`;
}

export const sayLines = ({ lines_added: more, lines_removed: less }: Pick<SavedVersion, "lines_added" | "lines_removed">): string =>
  [more > 0 && `${plural(more, "line")} added`, less > 0 && `${plural(less, "line")} removed`].filter(Boolean).join(", ");

/** The same under a heading that says "Lines": "14 added, 2 removed". */
export const sayFew = (v: Pick<SavedVersion, "lines_added" | "lines_removed">): string => sayLines(v).replace(/ lines?/g, "");
