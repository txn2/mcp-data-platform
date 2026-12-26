import { Globe, Lock, LogIn, type LucideIcon } from "lucide-react";

import type { EnvironmentFacts, SiteEnvironment } from "@/api/sites/site";
import { plural } from "@/lib/values";

/** "3 people and 1 team", for whoever may know it. */
export function openTo(e: SiteEnvironment, facts?: EnvironmentFacts, internal?: number): { icon: LucideIcon; words: string } {
  if (e.public_domains.length > 0) return { icon: Globe, words: `Anyone, at ${e.public_domains[0]}` };
  if (e.access === "application") return { icon: LogIn, words: `Everyone who can sign in to ${e.application?.name ?? "the application"}` };
  if (e.internal_view) return { icon: Lock, words: `Everyone in the organization${internal ? `, ${plural(internal, "person", "people")}` : ""}` };
  return { icon: Lock, words: sayCounted(facts?.openers).join(", ") || "Only people it is shared with" };
}

/** "3 people", "1 team", for each kind there is. */
export function sayCounted({ people = 0, teams = 0, personas = 0 }: Partial<NonNullable<EnvironmentFacts["openers"]>> = {}): string[] {
  const words: [number, string, string][] = [[people, "person", "people"], [teams, "team", "teams"], [personas, "persona", "personas"]];
  return words.filter(([n]) => n > 0).map((w) => plural(...w));
}
