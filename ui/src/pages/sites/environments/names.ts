import type { Site, SiteFacts } from "@/api/sites/site";
import { bareAddress } from "../words";

// The names of environments, and the addresses they give.

export const slugOf = (typed: string) => typed.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^[-0-9]+|-+$/g, "");

/** Why an environment cannot have the name, or "". */
export function nameProblem(site: Site, name: string, now?: string): string {
  if (!name) return "Start with a letter. Use lowercase letters, numbers and hyphens.";
  if (name === now) return "This is the current name.";
  return site.environments.some((e) => e.name === name) ? "This site already has an environment with this name." : "";
}

/** "pages.example.net", or "" while sites get no address of their own. */
function pagesDomain(site: Site) {
  const any = bareAddress(site.pages_addresses.dev ?? Object.values(site.pages_addresses).find(Boolean) ?? "");
  return any.slice(any.indexOf(".") + 1);
}

/** The address of the site without an environment, or "". */
export const mainAddress = (site: Site) => (pagesDomain(site) ? `${site.name}.${pagesDomain(site)}` : "");
/** The address of one environment that is not the main one, or "". */
export const addressFor = (site: Site, environment: string) => (pagesDomain(site) ? `${site.name}--${environment}.${pagesDomain(site)}` : "");

export const versionOf = (facts: SiteFacts | undefined, environment: string) => facts?.environments.find((e) => e.name === environment)?.version;

/** The order with the environment at another place. */
export function orderWith(site: Site, name: string, after: string): string[] {
  const rest = site.environments.map((e) => e.name).filter((n) => n !== name);
  const at = rest.indexOf(after) + 1;
  return [...rest.slice(0, at), name, ...rest.slice(at)];
}

/** Where it can stand: dev stays the first one, and prod the last. */
export const placesFor = (site: Site, name = "") => site.environments.slice(0, -1).map((e) => e.name).filter((n) => n !== name);
