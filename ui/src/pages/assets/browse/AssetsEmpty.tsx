import { File, Search, Star, Users } from "lucide-react";
import { Button } from "@/components/ui/button";
import { EmptyState } from "@/components/patterns/EmptyState";
import type { Scope } from "@/components/ScopeFilter";
import { TOO_SHORT } from "@/lib/typedSearch";

/**
 * What an empty Assets list says, which depends on why it is empty: a query
 * that matched nothing, a scope nobody has shared into, or an account that has
 * not saved an asset yet.
 */
export function AssetsEmpty({
  scope,
  searching,
  query,
  tooShort,
  starred,
}: {
  scope: Scope;
  searching: boolean;
  query: string;
  /** The search has fewer letters than it waits for (#3251). */
  tooShort?: boolean;
  /** The Starred filter is on (#3073): how to clear it, and whether other filters are on too. */
  starred?: { onClear: () => void; otherFilters: boolean };
}) {
  if (starred) {
    return (
      <EmptyState
        icon={Star}
        action={
          <Button variant="outline" size="sm" onClick={starred.onClear}>
            {starred.otherFilters ? "Clear filters" : "Clear Starred"}
          </Button>
        }
      >
        <p className="font-medium">No starred assets match</p>
        <p className="text-xs">Star an asset to find it here, or clear the filter.</p>
      </EmptyState>
    );
  }
  if (tooShort) {
    return (
      <EmptyState icon={Search}>
        <p className="font-medium">{TOO_SHORT}</p>
      </EmptyState>
    );
  }
  if (searching) {
    return (
      <EmptyState icon={Search}>
        <p className="font-medium">No assets match &ldquo;{query}&rdquo;</p>
      </EmptyState>
    );
  }
  if (scope === "shared") {
    return (
      <EmptyState icon={Users}>
        <p className="font-medium">No shared assets</p>
        <p className="text-xs">Assets others share with you will appear here.</p>
      </EmptyState>
    );
  }
  if (scope === "all") {
    return (
      <EmptyState icon={File}>
        <p className="font-medium">No assets</p>
      </EmptyState>
    );
  }
  // #1015: the moment someone has nowhere to put a file they wrote themselves
  // is the moment to say assets are not that place.
  return (
    <EmptyState icon={File}>
      <p className="font-medium">No assets yet</p>
      <div className="mx-auto mt-3 max-w-md space-y-2 text-xs">
        <p>
          Assets are interactive dashboards, visualizations, and documents created during your
          conversations.
        </p>
        <p>
          Try asking your assistant to <em>"create an interactive dashboard"</em> or{" "}
          <em>"save this as an asset"</em> to get started.
        </p>
        <p>A file you wrote yourself and want used as-is belongs in Resources, not here.</p>
      </div>
    </EmptyState>
  );
}
