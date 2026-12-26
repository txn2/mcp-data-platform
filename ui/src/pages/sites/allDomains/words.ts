import { Boxes, Globe } from "lucide-react";

import type { AnyDomain } from "@/api/sites/domains";
import { toSite } from "../words";

/** Which of the three lists. */
export type Show = "all" | "attention" | "addresses";
export const NOUNS: Record<Show, [string, string]> = { all: ["domain", "domains"], attention: ["domain", "domains"], addresses: ["site address", "site addresses"] };

export const SETTINGS = "/admin/settings/sites";

export const OPEN_WORDS: Record<AnyDomain["access"], string> = { anyone: "Anyone", sign_in: "People must sign in", endpoints: "Each endpoint decides" };

/** "store-finder, prod", or the name of the application. */
export const sayServes = (d: AnyDomain) => d.application ?? [d.site, d.environment].filter(Boolean).join(", ");

/** What it is there: the main one, one that leads to it, or an address by itself. */
export function sayRole(d: AnyDomain): string {
  if (d.opens === "application") return "Application";
  if (!d.state) return d.hostname.split(".")[0] === d.site ? "Address for visitors" : "Address of one environment";
  if (d.primary) return "Main domain";
  return d.mode === "redirect" && d.redirects_to ? `Redirects to ${d.redirects_to}` : "Site";
}

/** Where what it opens is changed. */
export const whereOf = (d: AnyDomain, address = false) =>
  d.application
    ? { label: "Open the application", icon: Boxes, to: `/applications/${encodeURIComponent(d.application)}` }
    : address ? { label: "Open the site", icon: Globe, to: toSite(d.site!) } : { label: "Open the domains of the site", icon: Globe, to: toSite(d.site!, "/domains") };
