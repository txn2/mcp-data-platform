import { BadgeCheck, IdCard, KeyRound, TriangleAlert, type LucideIcon } from "lucide-react";

import type { Grant, Principal, PrincipalKind } from "@/api/automations/access";
import { plural, sayCount, sayWhen } from "@/lib/values";

// The words for a persona, a role and an API key that may use an automation.

export const KIND: Record<PrincipalKind, { name: string; several: string; group: string; icon: LucideIcon }> = {
  persona: { name: "Persona", several: "personas", group: "Personas", icon: IdCard },
  role: { name: "Role", several: "roles", group: "Roles from your sign-in system", icon: BadgeCheck },
  api_key: { name: "API key", several: "API keys", group: "API keys", icon: KeyRound },
  deleted_key: { name: "API key", several: "API keys", group: "API keys", icon: TriangleAlert },
};

export const nameOfGrant = (p: Principal) => p.display_name || p.principal;
export const idOfGrant = (p: Pick<Principal, "principal_kind" | "principal">) => `${p.principal_kind}:${p.principal}`;
export const isGone = (p: Principal) => p.missing || p.principal_kind === "deleted_key";

/** How many people it is, or when a program used it last. */
export function sayWhoItIs(p: Principal): string {
  if (p.principal_kind === "deleted_key") return "This key was deleted. It lets nobody in.";
  if (p.missing) return `This ${KIND[p.principal_kind].name.toLowerCase()} does not exist any more. A new one with this name would have access.`;
  if (p.principal_kind === "api_key") return p.last_used_at ? `Last used ${sayWhen(new Date(p.last_used_at))}` : "Never used";
  const n = p.people ?? 0;
  if (p.principal_kind === "persona") return n > 0 ? plural(n, "person", "people") : "Nobody has it";
  return n > 0 ? `${plural(n, "person", "people")} had it at the last sign-in` : "Nobody had it at the last sign-in";
}

/** "2 personas or roles have", "One API key has". */
export function sayKinds(grants: Grant[]): string {
  const kinds = [...new Set(grants.map((g) => (g.principal_kind === "deleted_key" ? "api_key" : g.principal_kind)))];
  if (grants.length === 1) return `One ${kinds[0] === "api_key" ? "API key" : KIND[kinds[0]!].name.toLowerCase()} has`;
  const names = kinds.map((k) => KIND[k].several);
  const last = names.pop()!;
  return `${sayCount(grants.length)} ${names.length > 0 ? `${names.join(", ")} or ${last}` : last} have`;
}

/** What stops when it can no longer use the automation. */
export function sayRemoved(p: Principal): string {
  if (isGone(p)) return `This ${p.principal_kind === "deleted_key" ? "API key" : KIND[p.principal_kind].name.toLowerCase()} does not exist any more, so nothing stops working.`;
  const stops = p.principal_kind === "api_key" ? "Programs that use this key can no longer start the automation." : `People with this ${KIND[p.principal_kind].name.toLowerCase()} can no longer run it, unless they have access in another way. They can still open the runs that they started.`;
  return `${stops} Runs that have started go on.`;
}
