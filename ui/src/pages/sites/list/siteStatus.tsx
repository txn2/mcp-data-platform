import { ArrowRight, Ban, CircleDashed, GitBranch, Package, TriangleAlert, type LucideIcon } from "lucide-react";

import type { SiteNote, SiteRow } from "@/api/sites/siteList";
import { cn } from "@/lib/utils";
import { plural } from "@/lib/values";
import { bareAddress, toSite } from "../words";

// What is different about a site, in words, and the page where it is put right.

interface Said {
  text: string;
  icon: LucideIcon;
  bad?: boolean;
  to: string;
  /** "the domains", in "Open the domains". */
  where: string;
}

const ENVIRONMENTS = { to: "/environments", where: "the environments" };

const WORDS: Record<SiteNote["kind"], (note: SiteNote, site: SiteRow) => Said> = {
  domain: () => ({ text: "Domain problem", icon: TriangleAlert, bad: true, to: "/domains", where: "the domains" }),
  offline: (n) => ({ text: `${n.environment} is offline`, icon: Ban, bad: true, ...ENVIRONMENTS }),
  redirect: (n) => ({ text: `${n.environment} redirects`, icon: ArrowRight, ...ENVIRONMENTS }),
  behind: (n) => ({ text: `${n.environment} is ${plural(n.behind ?? 1, "release")} behind`, icon: Package, ...ENVIRONMENTS }),
  not_live: (n) => ({ text: `Not in ${n.environment} yet`, icon: CircleDashed, ...ENVIRONMENTS }),
  branch: (n) => ({ text: n.of ? `Branch of ${n.of}` : "A branch", icon: GitBranch, to: "/release", where: "what is not released yet" }),
  new: () => ({ text: "Nothing published yet", icon: CircleDashed, ...ENVIRONMENTS }),
};

export const saidOf = (site: SiteRow): Said[] => site.status.map((n) => WORDS[n.kind](n, site)).map((s) => ({ ...s, to: toSite(site.name, s.to) }));
export const UP_TO_DATE = "Up to date";
export const sayStatus = (site: SiteRow) => saidOf(site).map((s) => s.text).join(", ") || UP_TO_DATE;

/** Where one line has to do: the most serious one, and how many more there are. */
export function firstNote([first, ...more]: Said[]): Said | undefined {
  return first && more.length > 0 ? { ...first, text: `${first.text} and ${more.length} more` } : first;
}

export const NO_ADDRESS = "No public address yet";
export const sayAddress = (site: SiteRow) => (site.address ? bareAddress(site.address) : NO_ADDRESS);

export const FILTER_WORDS: Record<string, string> = {
  domain: "Domain problem", offline: "Offline", redirect: "Redirects", new: "Nothing published yet", branch: "Branch of another site", not_live: "Not in prod yet", behind: "prod is behind", up_to_date: UP_TO_DATE,
};

/** One of them, with its sign. */
export function Noted({ said, className }: { said: Said; className?: string }) {
  const Icon = said.icon;
  return (
    <span className={cn("inline-flex max-w-full min-w-0 items-center gap-1.25 align-middle", said.bad ? "text-destructive" : "text-foreground", className)}>
      <Icon aria-hidden className="size-3.5 shrink-0" />
      <span className="truncate">{said.text}</span>
    </span>
  );
}
