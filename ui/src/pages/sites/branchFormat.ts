import type { BranchChange, BranchCheck, SiteBranch, SiteBranchSummary } from "@/api/portal/hooks/sites";
import { plural } from "./releaseFormat";
import { day } from "./siteFormat";

// How a branch and its checks read (#2893).

/** startedFrom is what a branch started from: "prod release 82", "empty". */
export function startedFrom(b: Pick<SiteBranch, "started_from" | "start_release">): string {
  return b.started_from === "empty" ? "empty" : `${b.started_from} release ${b.start_release}`;
}

export const STATUS_LABEL: Record<SiteBranch["status"], { label: string; variant: "info" | "success" | "muted" }> = {
  open: { label: "Open", variant: "info" },
  released: { label: "Released", variant: "success" },
  closed: { label: "Closed", variant: "muted" },
};

/** statusNote is what stands beside a branch's status in its original's list. */
export function statusNote(b: SiteBranchSummary): string {
  const ended = b.ended_at ? day(b.ended_at) : "";
  if (b.status === "released") return `as release ${b.original_release}${ended ? `, ${ended}` : ""}`;
  if (b.status === "closed") return ended;
  return b.releases === 0 ? "no release yet" : `${plural(b.releases, "release")} since`;
}

export const THERE_LABEL: Record<BranchChange["there"], string> = { changed: "Changed", added: "Added", removed: "Removed" };

export const HERE_LABEL: Record<BranchChange["here"], string> = {
  changed: "Changed here too",
  unchanged: "Not changed",
  missing: "Missing",
  still_here: "Still here",
  same: "The same",
};

/** changesSummary is the original's changes in one sentence, for the release dialog. */
export function changesSummary(c: BranchCheck): string {
  const open = c.changes.filter((x) => x.here !== "same");
  if (open.length === 0) return `No changes on ${c.original} to copy`;
  const both = open.filter((x) => x.here === "changed").length;
  const rest = c.changes_total - (c.changes.length - open.length) - both;
  const parts = [both ? `${plural(both, "file")} changed on ${c.original} and here` : "", rest ? `${plural(rest, "file")} changed on ${c.original} and not here` : ""];
  return parts.filter(Boolean).join(", ");
}

/** missingSummary is the pages with no page or redirect, in one sentence. */
export function missingSummary(c: BranchCheck): string {
  const gone = c.missing_pages.filter((p) => p.left_gone).length;
  const missing = c.missing_total - gone;
  const left = gone ? `, ${gone} left gone` : "";
  return `${missing === 0 ? "No missing pages" : plural(missing, "missing page")}${left}`;
}
