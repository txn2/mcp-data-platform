import { SITE_TABS } from "@/lib/portalRoutes";
import type { Site } from "@/api/sites/site";
import { DEV, environmentOf } from "@/api/sites/site";

export type SiteTab = (typeof SITE_TABS)[number];

export const TAB_NAMES: Record<SiteTab, string> = {
  environments: "Environments",
  files: "Files",
  media: "Content",
  releases: "Releases",
  branches: "Branches",
  release: "Release this branch",
  access: "Access",
  domains: "Domains",
  traffic: "Traffic",
  history: "History",
};

const MANAGED: SiteTab[] = ["media", "branches", "release", "access"];
const ORDER = Object.keys(TAB_NAMES) as SiteTab[];

/** The tab behind an address: a branch has no branches of its own, and only a branch is released. */
export function tabHere(site: Pick<Site, "branch">, asked: SiteTab): SiteTab {
  if (site.branch) return asked === "branches" ? "release" : asked;
  return asked === "release" ? "branches" : asked;
}

/** The parts of the site the reader may open. */
export const tabsFor = (site: Site): SiteTab[] =>
  ORDER.filter((t) => tabHere(site, t) === t).filter((t) => {
    if (site.permissions.manage) return true;
    // Files are those of dev.
    return t === "files" ? environmentOf(site, DEV) !== undefined : !MANAGED.includes(t);
  });
