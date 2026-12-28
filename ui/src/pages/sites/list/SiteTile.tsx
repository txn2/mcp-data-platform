import { useState } from "react";
import { ArrowRight, Ban, Globe, type LucideIcon } from "lucide-react";

import { pictureOf } from "@/api/sites/site";
import type { SiteRow } from "@/api/sites/siteList";
import { AuthImg } from "@/components/AuthImg";
import { cn } from "@/lib/utils";

const SMALL = "h-7 w-11.5 shrink-0 rounded-sm border";

function signOf({ environments }: SiteRow): LucideIcon {
  const last = environments[environments.length - 1];
  if (last?.status === "offline") return Ban;
  return last?.status === "redirect" ? ArrowRight : Globe;
}

/** A picture of the site beside its name, small unless `className` says how large. It says nothing the name and the line do not say. */
export function SiteTile({ site, className = SMALL }: { site: SiteRow; className?: string }) {
  const [failed, setFailed] = useState(false);
  const shown = site.environments.find((e) => e.name === site.picture_of);
  if (shown && shown.release > 0 && !failed) {
    return <AuthImg src={pictureOf(site.name, shown.name, shown.release)} alt="" className={cn("bg-muted object-cover object-top", className)} onLoadFailed={() => setFailed(true)} onError={() => setFailed(true)} />;
  }
  const Sign = signOf(site);
  return <span aria-hidden className={cn("grid place-items-center border-dashed bg-muted text-muted-foreground", className)}><Sign className={className === SMALL ? "size-3.5" : "size-6"} /></span>;
}
