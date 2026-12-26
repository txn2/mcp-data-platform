import type { AccessChange, Combine, HeldPersona, RulePreview } from "@/api/admin/hooks/personaRule";
import type { Risk } from "@/lib/settings";
import { finds } from "@/lib/picker";
import { plural, sayCount } from "@/lib/values";
import type { SectionPlan } from "../section/meet";

// Which personas somebody works with whose roles give several (#3526).

export interface RuleForm {
  combine: Combine;
}

/** What is known of the people a change would affect: `failed` when they could not be listed. */
export interface Affected {
  preview?: RulePreview;
  failed: boolean;
}

/** "4 people can do more, 1 can do less" */
export function sayAffected({ more, less }: Pick<RulePreview, "more" | "less">): string {
  const said = [more && `${plural(more, "person", "people")} gain access`, less && `${more ? sayCount(less) : plural(less, "person", "people")} lose access`].filter(Boolean);
  return said.join(", ") || "No access changes";
}

function riskOf(now: Combine, { preview, failed }: Affected): Risk[] {
  if (preview?.changes.length === 0) return [];
  const all = now === "all";
  const who = preview ? `${sayAffected(preview)}, immediately.${all ? " People whose access was limited on purpose by another persona may gain access." : ""}` : failed ? "The affected people could not be determined." : "The affected people are still being counted.";
  return [{ title: all ? "Combine all personas?" : "Use only one persona per person?", text: who, act: "Change" }];
}

export const rulePlan = (affected: Affected): SectionPlan<Partial<RuleForm>, RuleForm, object> => ({
  ...RULE,
  risks: (was, now) => (was.combine === now.combine ? [] : riskOf(now.combine, affected)),
});

export const RULE: SectionPlan<Partial<RuleForm>, RuleForm, object> = {
  id: "personas",
  path: "/settings/personas",
  fields: [{ id: "combine", label: "When several personas apply", say: (c: Combine) => (c === "all" ? "all personas are combined" : "only the persona with the highest priority is used") }],
  read: (s) => ({ combine: s.combine ?? "priority" }),
  write: (f) => f,
};

const names = (all: HeldPersona[]) => all.map((p) => p.display_name || p.name).join(", ");

/** What somebody has now and would have then, by name. */
export function sayHeld({ now = [], then = [] }: AccessChange): string {
  const outside = [now, then].find((all) => all.length === 1 && all[0]!.external);
  const said = (all: HeldPersona[]) => `${all.length === 1 ? "only " : ""}${names(all) || "none"}${all === outside ? ", which is for people outside your company" : ""}`;
  const added = then.filter((p) => !now.some((n) => n.name === p.name));
  if (!outside && now.length > 0 && now.every((n) => then.some((p) => p.name === n.name))) return `Now ${said(now)}. After the change, also ${names(added)}`;
  return `Now ${said(now)}. After the change, ${said(then)}`;
}

/** The people whose name, address or personas fit what is typed. */
export const peopleFound = (changes: AccessChange[], text: string) => changes.filter((c) => finds({ id: c.email, name: c.name || c.email, words: names([...(c.now ?? []), ...(c.then ?? [])]) }, text));
