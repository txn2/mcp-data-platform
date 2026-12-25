import type { Refusal } from "@/api/applications/types";
import type { JobResult } from "@/components/ui/job";
import { sayRange } from "../interfaceVersion";
import { siteName } from "../words";

// Why a release was refused for a site, by the code of the answer (#3375).

const CODES = { contract: "site-contract", notReady: "site-not-ready" } as const;

const codeOf = ({ type = "" }: Refusal) => type.slice(type.lastIndexOf(":") + 1);

/** The sites that stop the release, when nothing else does. */
export function siteRefusal(refusal: Refusal): { sites: string[]; mayForce: boolean } | null {
  const code = codeOf(refusal);
  if (code !== CODES.contract && code !== CODES.notReady) return null;
  return { sites: (refusal.sites ?? []).map((s) => s.part_id), mayForce: refusal.can_force === true };
}

const named = (sites: string[]) => (sites.length ? sites.map((id) => `“${siteName(id)}”`).join(" and ") : "A site");

/** Nothing was released: what is wrong with the site, and what to do. */
export function saySiteRefusal(refusal: Refusal, still: string): JobResult {
  const { sites = [], can_force } = refusal;
  const who = named(sites.map((s) => s.part_id));
  const one = sites.length < 2;
  if (codeOf(refusal) === CODES.notReady) {
    return { title: one ? "A site has no release" : "Some sites have no release", text: `Nothing was released. ${who} ${one ? "has" : "have"} no release that this application could use, or it could not be read.`, todo: `Publish a release of the ${one ? "site" : "sites"}, then release again.`, still };
  }
  const works = sites.filter((s) => s.works_with).map((s) => `Release ${s.release} of “${siteName(s.part_id)}” works with interface version ${sayRange(s.works_with!)}, and this application has version ${s.contract}.`);
  return {
    title: one ? "A site does not work with this release" : "Some sites do not work with this release",
    text: `Nothing was released. Parts of ${who} may stop working. ${works.join(" ")}`.trim(),
    todo: can_force ? "Update the site first, or release anyway and update it later." : "Update the site first, then release again.",
    still,
  };
}
