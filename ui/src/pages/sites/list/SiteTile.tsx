import { useState } from "react";
import { ArrowRight, Ban, Globe, type LucideIcon } from "lucide-react";

import { pictureOf } from "@/api/sites/site";
import type { SiteRow } from "@/api/sites/siteList";
import { AuthImg } from "@/components/AuthImg";

const BOX = "h-7 w-11.5 shrink-0 rounded-sm border bg-muted";

function signOf({ environments }: SiteRow): LucideIcon {
  const last = environments[environments.length - 1];
  if (last?.status === "offline") return Ban;
  return last?.status === "redirect" ? ArrowRight : Globe;
}

/** A small picture of the site beside its name. It says nothing the row does not say. */
export function SiteTile({ site }: { site: SiteRow }) {
  const [failed, setFailed] = useState(false);
  const shown = site.environments.find((e) => e.name === site.picture_of);
  if (shown && shown.release > 0 && !failed) {
    return <AuthImg src={pictureOf(site.name, shown.name, shown.release)} alt="" className={`${BOX} object-cover object-top`} onLoadFailed={() => setFailed(true)} onError={() => setFailed(true)} />;
  }
  const Sign = signOf(site);
  return <span aria-hidden className={`${BOX} grid place-items-center border-dashed text-muted-foreground`}><Sign className="size-3.5" /></span>;
}
