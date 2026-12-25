import type { SiteEnvironment, SiteFacts } from "@/api/sites/site";
import { listed } from "@/lib/peopleWords";
import { plural } from "@/lib/values";
import { sayCounted } from "../environments/openTo";

const SHOWN = 2;

/** Who opens an environment, in one sentence: anyone, the organization, or those it is shared with. */
export function sayOpeners(e: SiteEnvironment, facts?: SiteFacts): string {
  const domains = e.public_domains;
  const inside = openInside(e, facts);
  if (domains.length === 0) return `${inside}.`;
  const more = domains.length - SHOWN;
  const at = more > 0 ? `${domains.slice(0, SHOWN).join(", ")} and ${plural(more, "other domain")}` : listed(domains);
  return `Anyone, without signing in, at ${at}. At its other addresses: ${inside.charAt(0).toLowerCase()}${inside.slice(1)}.`;
}

function openInside(e: SiteEnvironment, facts?: SiteFacts): string {
  if (e.access === "application") return `Everyone who can sign in to ${e.application?.name ?? "the application"}`;
  if (e.internal_view) return "Everyone in the organization, after signing in";
  return `${listed(sayCounted(facts?.environments.find((f) => f.name === e.name)?.openers)) || "Only people it is shared with"}, after signing in`;
}
