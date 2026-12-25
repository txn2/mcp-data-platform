import type { SavedVersion } from "@/api/automations/versions";
import { Badge } from "@/components/ui/badge";
import { listed } from "@/lib/peopleWords";

/** "Your assistant", "The automation “Sync Query Templates”, for Sam Lee". */
export function saySavedBy(v: Pick<SavedVersion, "by_assistant" | "by_automation" | "saved_by">, nameOf: (email: string) => string): string {
  const name = nameOf(v.saved_by);
  const you = name === "You";
  if (v.by_automation) return `The automation “${v.by_automation.display_name || v.by_automation.name}”, for ${you ? "you" : name}`;
  if (v.by_assistant) return you ? "Your assistant" : `The assistant of ${name}`;
  return name;
}

/** The same in the middle of a sentence. */
export const saySavedByIn = (v: Parameters<typeof saySavedBy>[0], nameOf: (email: string) => string): string => saySavedBy(v, nameOf).replace(/^(You|Your|The)\b/, (w) => w.toLowerCase());

type Marked = Pick<SavedVersion, "runs_now" | "never_used" | "environments">;

function sayRuns({ runs_now: now, environments }: Marked, library: boolean): string {
  if (environments?.length) return `Runs in ${listed(environments)}`;
  return now ? (library ? "Newest" : "Runs now") : "";
}

export function marksOf(v: Marked, library: boolean): string[] {
  const runs = sayRuns(v, library);
  return [runs, v.never_used && !runs ? "Never used" : ""].filter(Boolean);
}

export function Marks({ of, library }: { of: Marked; library: boolean }) {
  const marks = marksOf(of, library);
  return marks.map((m) => <Badge key={m} variant={m === "Never used" ? "muted" : "default"}>{m}</Badge>);
}
