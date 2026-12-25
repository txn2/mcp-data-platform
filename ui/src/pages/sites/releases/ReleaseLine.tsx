import { Clock, LoaderCircle, TriangleAlert } from "lucide-react";

import type { ReleaseRow } from "@/api/sites/releases";
import { isChecking, type CheckStatus } from "@/api/sites/scripts";
import type { Site } from "@/api/sites/site";
import { Marked } from "@/components/patterns/Marked";
import { ActionMenu } from "@/components/ui/action-menu";
import { Badge } from "@/components/ui/badge";
import { When } from "@/components/ui/values";
import { plural, sayCount, sayWhen } from "@/lib/values";
import { PersonName } from "../frame/SiteHead";
import { PageLink, Quiet } from "../parts";
import { toRelease, type Navigate } from "../words";
import { sayChanges, sayOrigin } from "./sayRelease";
import { useReleaseMenu } from "./useReleaseMenu";

/** Who made it. For an assistant, whose it is. */
export const Maker = ({ release: r }: { release: Pick<ReleaseRow, "created_by" | "by_agent"> }) => <>{r.by_agent && "an assistant for "}<PersonName email={r.created_by} /></>;

/** When its files go, and because of which environment. */
export function sayLeaving({ at, environment, keeps }: NonNullable<ReleaseRow["leaving"]>): string {
  const why = keeps > 0 ? `, because ${environment || "the site"} keeps only its last ${plural(keeps, "release")}` : "";
  return `Its files will be deleted ${sayWhen(new Date(at))}${why}`;
}

function Scripts({ check }: { check?: { status: CheckStatus; errors: number } }) {
  if (!check) return null;
  if (isChecking(check.status)) return <span className="flex items-center gap-1.5"><LoaderCircle aria-hidden className="size-3.5 shrink-0 animate-spin motion-reduce:animate-none" />Checking the scripts</span>;
  return check.status === "errors" ? <span className="flex items-center gap-1.5 text-destructive"><TriangleAlert aria-hidden className="size-3.5 shrink-0" />The scripts have {plural(check.errors, "mistake")}</span> : null;
}

/** One release in the list: its number, what it changed, and when and by whom. */
export function ReleaseLine({ site, release: r, check, find = "", search = "", onNavigate }: {
  site: Site;
  release: ReleaseRow;
  check?: { status: CheckStatus; errors: number };
  find?: string;
  /** The list it was opened from, for the way back. */
  search?: string;
  onNavigate: Navigate;
}) {
  const menu = useReleaseMenu(site);
  const to = toRelease(site.name, r.number, search);
  const origin = sayOrigin(r.origin);
  return (
    <li className="grid grid-cols-[minmax(0,1fr)_auto] items-start gap-x-4 gap-y-1 border-b px-2 py-2.5 last:border-b-0 md:grid-cols-[11rem_minmax(0,1fr)_10rem_auto]">
      <span className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 max-md:min-h-11">
        <PageLink to={to} onNavigate={onNavigate} className="font-semibold">Release {sayCount(r.number)}</PageLink>
        {r.served_in.map((e) => <Badge key={e}>{e}</Badge>)}
      </span>
      <div className="col-span-2 grid min-w-0 gap-0.5 md:col-span-1">
        <span className="line-clamp-2 wrap-anywhere">{r.note.trim() ? <Marked text={r.note} find={find} /> : <Quiet>No note</Quiet>}</span>
        <Quiet className="wrap-anywhere">{sayChanges(r.changes)}{origin && `. ${origin}`}</Quiet>
        <Scripts check={check} />
        {find && r.match && <Quiet className="wrap-anywhere">In this release: {r.match}</Quiet>}
        {r.deleted && <Quiet>The files of this release were deleted. The note is kept.</Quiet>}
        {r.leaving && <span className="flex items-start gap-1.5 text-warn"><Clock aria-hidden className="mt-0.75 size-3.5 shrink-0" />{sayLeaving(r.leaving)}</span>}
      </div>
      <Quiet className="col-span-2 min-w-0 wrap-anywhere md:col-span-1"><When at={r.created_at} /><span className="md:hidden">, </span><span className="md:block"><Maker release={r} /></span></Quiet>
      <span className="max-md:col-start-2 max-md:row-start-1"><ActionMenu label={`More for release ${r.number}`} groups={menu(r, { onOpen: () => onNavigate(to) })} /></span>
    </li>
  );
}
