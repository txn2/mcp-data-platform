import { ArrowRight, ArrowRightLeft, Download, Link, Package, Undo2 } from "lucide-react";

import type { ReleaseRow } from "@/api/sites/releases";
import { DEV, environmentAfter, mayChange, type Site, type SiteEnvironment } from "@/api/sites/site";
import type { Action } from "@/components/ui/action-menu";
import { copyLink } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { useSiteDialog } from "../frame/dialogs";
import { toRelease } from "../words";

/** The environments a release can go to now: those after one that has it. */
export const nextFor = (site: Site, r: ReleaseRow): SiteEnvironment[] =>
  r.served_in.flatMap((name) => environmentAfter(site, name) ?? []).filter((e) => e.release !== r.number);

/** The environments that had it, have a newer one now, and still keep it. */
const backFor = (site: Site, r: ReleaseRow) => site.environments.filter((e) => e.name !== DEV && e.release > r.number && r.kept_by.includes(e.name)).reverse();

/** What can be done with a release, in a row of the list and on its own page. */
export function useReleaseMenu(site: Site) {
  const ask = useSiteDialog();
  return (r: ReleaseRow, first: { onOpen: () => void } | { onCompare?: () => void }): Action[][] => {
    const change = mayChange(site) && !r.deleted;
    return [
      "onOpen" in first
        ? [{ id: "open", label: "Open", icon: Package, onSelect: first.onOpen }]
        : first.onCompare ? [{ id: "compare", label: "Compare with…", icon: ArrowRightLeft, onSelect: first.onCompare }] : [],
      change
        ? [
            ...nextFor(site, r).map((e) => ({ id: `to-${e.name}`, label: `Promote to ${e.name}…`, icon: ArrowRight, onSelect: () => ask({ kind: "promote", environment: e.name }) })),
            ...backFor(site, r).map((e) => ({ id: `back-${e.name}`, label: `Roll back ${e.name} to this release…`, icon: Undo2, onSelect: () => ask({ kind: "rollback", environment: e.name, release: r.number }) })),
          ]
        : [],
      [
        { id: "link", label: "Copy link", icon: Link, onSelect: () => copyLink(inBase(toRelease(site.name, r.number))) },
        ...(site.permissions.manage && !r.deleted ? [{ id: "download", label: "Download…", icon: Download, onSelect: () => ask({ kind: "download", release: r.number }) }] : []),
      ],
    ].filter((group) => group.length > 0);
  };
}
