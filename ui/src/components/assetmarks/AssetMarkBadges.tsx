import type { ComponentProps } from "react";
import { Check } from "lucide-react";
import type { Asset, AssetStatusValue } from "@/api/portal/types";
import { Badge } from "@/components/ui/badge";
import { cn } from "@/lib/utils";

/**
 * An asset's status and Verified badges (#2502, #2503), as the viewer header,
 * a card and a table row show them. A status grants nothing; the badge only
 * says how far along the asset is.
 */

/** The label each status reads as. */
export const STATUS_LABEL: Record<AssetStatusValue, string> = {
  draft: "Draft",
  published: "Published",
  deprecated: "Deprecated",
};

/** The one-line meaning each status carries in the Status menu. */
export const STATUS_MEANING: Record<AssetStatusValue, string> = {
  draft: "still being worked on",
  published: "finished, ready to use",
  deprecated: "with a note",
};

const STATUS_LOOK: Record<AssetStatusValue, ComponentProps<typeof Badge>["variant"]> = { draft: "info", published: "success", deprecated: "warning" };

/** A status, as a shape and a word. */
export function StatusBadge({ status }: { status: AssetStatusValue }) {
  return <Badge variant={STATUS_LOOK[status]} data-testid="asset-status-badge">{STATUS_LABEL[status]}</Badge>;
}

/** The Verified badge. */
export function VerifiedBadge({ className }: { className?: string }) {
  return <Badge variant="success" className={className} data-testid="asset-verified-badge"><Check strokeWidth={3} aria-hidden />Verified</Badge>;
}

/** The marker on a verified asset that has a newer version than the one checked. */
export function ChangedSinceVerifiedBadge() {
  return <Badge variant="warning" data-testid="asset-changed-since-verified">Changed since verified</Badge>;
}

/**
 * Every badge an asset carries, in reading order: its status, Verified, and
 * Changed since verified. Nothing when it carries none. `small` is for a card
 * and a table, which leave the Changed since verified marker to the viewer.
 */
export function AssetMarkBadges({
  asset,
  small,
  className,
}: {
  asset: Pick<Asset, "status" | "verification">;
  small?: boolean;
  className?: string;
}) {
  const { status, verification } = asset;
  if (!status && !verification) return null;
  const changed = Boolean(verification?.changed_since_verified) && !small;
  return (
    <span className={cn("inline-flex flex-wrap items-center gap-x-2.5 align-middle leading-4", className)}>
      {status && <StatusBadge status={status.value} />}
      {/* A phone has one line for these, and the marker after it says both. */}
      {verification && <VerifiedBadge className={cn(changed && "max-md:hidden")} />}
      {changed && <ChangedSinceVerifiedBadge />}
    </span>
  );
}

/** A short date ("Nov 12"), with the year when it is not this one. */
export function shortDate(iso: string | undefined): string {
  if (!iso) return "";
  const at = new Date(iso);
  if (Number.isNaN(at.getTime())) return "";
  const thisYear = at.getFullYear() === new Date().getFullYear();
  return at.toLocaleDateString(undefined, { month: "short", day: "numeric", year: thisYear ? undefined : "numeric" });
}
