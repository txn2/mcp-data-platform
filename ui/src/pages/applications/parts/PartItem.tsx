import { Link, RefreshCw, X } from "lucide-react";

import { partKey } from "@/api/applications/parts";
import { ActionMenu } from "@/components/ui/action-menu";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { ItemLink } from "@/components/ui/values";
import { copyLink } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { KIND_ICON } from "../moves/Changes";
import { mayAddEnvironment, neverReleased, type AppPage } from "../page/asks";
import { pathOf, type PartRow } from "./partRows";

export interface PartDoing {
  onRemove: (row: PartRow) => void;
  onMode: (row: PartRow) => void;
}

function SiteVersion({ site, missing }: Pick<PartRow, "site" | "missing">) {
  if (missing) return <Badge variant="outline" className="text-warn">No environment</Badge>;
  if (site && !site.compatible) return <Badge variant="outline" className="text-warn">Does not work with this version</Badge>;
  return <span className="text-muted-foreground">{site?.release_mode === "coupled" ? "Updated with each release" : "Updated separately"}</span>;
}

/** How the newest version stands beside the last release. */
function Beside({ change, last }: Pick<PartRow, "change"> & { last?: number }) {
  if (!change || !last) return null;
  return <span className="flex flex-wrap items-center justify-end gap-1.5 text-muted-foreground max-md:justify-start"><Badge>{change.from ? "Changed" : "New"}</Badge>{change.from ? `Release ${last} has version ${change.from}` : `Not in release ${last}`}</span>;
}

/** Its version now, and the one the last release has. */
function Version({ row, detail }: { row: PartRow } & Pick<AppPage, "detail">) {
  const { part: { kind, state, latest_version }, change, site, missing } = row;
  if (state === "deleted") return <Badge variant="outline" className="text-warn">Deleted</Badge>;
  if (state === "closed") return null;
  if (kind === "site") return <SiteVersion site={site} missing={missing} />;
  if (latest_version === null) return kind === "script" ? <span className="text-muted-foreground">Version not known</span> : null;
  return <><span>Version {latest_version}</span><Beside change={change} last={detail.current_release?.number} /></>;
}

const isReleased = ({ part, change }: PartRow, detail: AppPage["detail"]) => !neverReleased(detail) && (part.kind === "schema" || (part.latest_version !== null && change?.from !== 0));
const hasMode = ({ part, missing }: PartRow) => part.kind === "site" && part.state === "ok" && !missing;

function menuOf(row: PartRow, to: string, { detail, admin, mayEdit }: AppPage, { onRemove, onMode }: PartDoing) {
  return {
    groups: [
      to ? [{ id: "link", label: "Copy link", icon: Link, onSelect: () => copyLink(inBase(to)) }] : [],
      mayEdit && hasMode(row) ? [{ id: "mode", label: "Change when it is updated…", icon: RefreshCw, onSelect: () => onMode(row) }] : [],
    ],
    destructive: mayEdit ? [{ id: "remove", label: "Remove from the application…", icon: X, reason: !admin && isReleased(row, detail) ? "Only an administrator can remove a part that is in a release." : undefined, onSelect: () => onRemove(row) }] : [],
  };
}

function Missing({ environment, ...page }: AppPage & { environment: string }) {
  return <p className="text-xs">The application has no environment called {environment}. {mayAddEnvironment(page) ? <Button type="button" variant="link" size="text" onClick={() => page.ask({ is: "add-environment" })}>Add environment…</Button> : "An administrator can add it."}</p>;
}

/** One part of the application. */
export function PartItem({ row, doing, ...page }: AppPage & { row: PartRow; doing: PartDoing }) {
  const { part, name, under, paused, missing } = row;
  const Icon = KIND_ICON[part.kind];
  const to = pathOf(part, page.detail.schema?.connection ?? "", page.admin);
  const menu = menuOf(row, to, page, doing);
  return (
    <li data-part={partKey(part.kind, part.id)} className="flex items-start gap-2.5 py-2.5">
      <Icon aria-hidden className="mt-0.5 size-4 shrink-0 text-muted-foreground max-md:mt-3.5" />
      <div className="flex min-w-0 flex-1 flex-wrap items-start justify-between gap-x-4 gap-y-0.5">
        <div className="min-w-0 flex-[1_1_16rem]">
          {to ? <ItemLink name={name} href={inBase(to)} onOpen={() => page.go(to)} /> : <span className="wrap-anywhere">{name}</span>}
          <p className="line-clamp-2 text-xs text-muted-foreground wrap-anywhere empty:hidden">{[under, paused && "Paused"].filter(Boolean).join(". ")}</p>
          {missing && <Missing environment={missing} {...page} />}
        </div>
        <div className="grid justify-items-end gap-0.5 text-right text-xs max-md:justify-items-start max-md:text-left"><Version row={row} detail={page.detail} /></div>
      </div>
      {(to || page.mayEdit) && <ActionMenu label={`More actions for ${name}`} {...menu} />}
    </li>
  );
}
