import { Boxes, Globe } from "lucide-react";

import type { AnyDomain } from "@/api/sites/domains";
import { toSite } from "../words";

/** Which of the three lists. */
export type Show = "all" | "attention" | "addresses";
export const NOUNS: Record<Show, [string, string]> = { all: ["domain", "domains"], attention: ["domain", "domains"], addresses: ["site address", "site addresses"] };

export const SETTINGS = "/admin/settings/sites";

export const OPEN_WORDS: Record<AnyDomain["access"], string> = { anyone: "Anyone", sign_in: "Sign-in required", endpoints: "Set for each endpoint" };

/** "store-finder, prod", or the name of the application. */
export const sayServes = (d: AnyDomain) => d.application ?? [d.site, d.environment].filter(Boolean).join(", ");

/** What it is there: the main one, one that leads to it, or an address by itself. */
export function sayRole(d: AnyDomain): string {
  if (d.opens === "application") return "Application";
  if (!d.state) return d.hostname.split(".")[0] === d.site ? "Main address" : "Environment address";
  if (d.primary) return "Main domain";
  return d.mode === "redirect" && d.redirects_to ? `Redirects to ${d.redirects_to}` : "Site";
}

/** Where what it opens is changed. */
export const whereOf = (d: AnyDomain, address = false) =>
  d.application
    ? { label: "Open application", icon: Boxes, to: `/applications/${encodeURIComponent(d.application)}` }
    : address ? { label: "Open site", icon: Globe, to: toSite(d.site!) } : { label: "Open site domains", icon: Globe, to: toSite(d.site!, "/domains") };
