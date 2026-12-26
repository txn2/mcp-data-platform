import type { ReactNode } from "react";
import { Package, Upload } from "lucide-react";

import { useReleaseList, type ReleaseRow } from "@/api/sites/releases";
import { useScriptChecks } from "@/api/sites/scripts";
import { mayChange, type Site } from "@/api/sites/site";
import { Pager } from "@/components/patterns/Pager";
import { SearchInput } from "@/components/patterns/SearchInput";
import { Button } from "@/components/ui/button";
import type { FilterChoice } from "@/components/ui/list-filters";
import { Loading, LoadingRows, NotLoaded, Note, Say } from "@/components/ui/say";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { isNarrowed, type ListState } from "@/lib/list";
import { useListAddress } from "@/lib/useListAddress";
import { plural, sayCount } from "@/lib/values";
import { useSiteDialog, type SitePageProps } from "../frame/dialogs";
import { Quiet } from "../parts";
import { ReleaseLine } from "./ReleaseLine";
import { ReleasePage } from "./ReleasePage";

/** The releases of a site (#3391), or the one the address names (#3392). */
export function ReleasesPage(props: SitePageProps) {
  const number = /\/releases\/(\d+)/.exec(props.location)?.[1];
  return number ? <ReleasePage key={number} {...props} number={Number(number)} /> : <Releases {...props} />;
}

const ALL = "all";

/** One value of a filter, or all of them. */
function Choose({ label, all, filter, options, state, onState }: { label: string; all: string; filter: string; options: FilterChoice[]; state: ListState; onState: (state: ListState) => void }) {
  const chosen = state.filters[filter]?.[0];
  if (options.length < 2 && !chosen) return null;
  return (
    <Select value={chosen ?? ALL} onValueChange={(v) => onState({ ...state, page: 1, filters: { ...state.filters, [filter]: v === ALL ? [] : [v] } })}>
      <SelectTrigger aria-label={label} className="min-w-40 max-md:flex-1"><SelectValue /></SelectTrigger>
      <SelectContent>
        <SelectItem value={ALL}>{all}</SelectItem>
        {options.map((o) => <SelectItem key={o.value} value={o.value}>{o.label}</SelectItem>)}
        {chosen && !options.some((o) => o.value === chosen) && <SelectItem value={chosen}>{chosen}</SelectItem>}
      </SelectContent>
    </Select>
  );
}

const STATES: Record<string, string> = { kept: "Files are kept", leaving: "Will be deleted soon", deleted: "Files were deleted" };

function Releases(props: SitePageProps) {
  const { site, location, onNavigate } = props;
  const [state, onState] = useListAddress(location, onNavigate);
  const list = useReleaseList(site.name, state);
  const { data } = list.query;
  if (!data) return list.query.isError ? <NotLoaded what="The releases" onRetry={() => void list.query.refetch()} /> : <Loading label="Loading the releases"><LoadingRows rows={8} /></Loading>;
  return data.all === 0 ? <NoReleases site={site} /> : <Listed {...props} list={list} data={data} state={state} onState={onState} />;
}

type List = ReturnType<typeof useReleaseList>;
interface ListedProps {
  list: List;
  state: ListState;
  onState: (state: ListState) => void;
}

function Listed({ site, location, onNavigate, list, data, state, onState }: SitePageProps & ListedProps & { data: NonNullable<List["query"]["data"]> }) {
  const checks = useScriptChecks(site.name, site.permissions.manage).data?.releases ?? {};
  const narrowed = isNarrowed(state);
  const several = data.all > 1;
  const start = several && !narrowed && state.page === 1;
  const line = (r: ReleaseRow, find = "") => <ReleaseLine key={r.number} site={site} release={r} check={checks[r.number]} find={find} search={searchOf(location)} onNavigate={onNavigate} />;
  return (
    <>
      {start && <OnlineNow rows={data.online.map((r) => line(r))} />}
      <section className="grid grid-cols-[minmax(0,1fr)] gap-2" aria-labelledby="all-releases">
        <h2 id="all-releases" className="text-base font-semibold">All releases <Quiet className="font-normal">{sayCount(data.all)}</Quiet></h2>
        {(several || narrowed) && <Narrow site={site} list={list} state={state} onState={onState} />}
        <Old list={list} />
        {narrowed && <Found n={data.total} onClear={() => onState({ ...state, q: "", filters: {}, page: 1 })} />}
        <ul aria-label="All releases" className="border-t empty:hidden">{list.rows.map((r) => line(r, state.q.trim()))}</ul>
        {data.total > data.per_page && <Pager page={state.page} perPage={data.per_page} total={data.total} onPage={(page) => onState({ ...state, page })} />}
      </section>
    </>
  );
}

const searchOf = (location: string) => /\?[^#]*/.exec(location)?.[0] ?? "";

const Old = ({ list }: { list: List }) => list.pageFailed && <Note tone="error" title="The newest answer did not load."><Button type="button" variant="link" className="px-1" onClick={list.onAgain}>Try again</Button></Note>;

function Found({ n, onClear }: { n: number; onClear: () => void }) {
  if (n > 0) return <p role="status" className="text-muted-foreground">{plural(n, "release")} found</p>;
  return <p role="status">No release was found. <Button type="button" variant="link" className="px-1" onClick={onClear}>Clear search and filters</Button></p>;
}

function NoReleases({ site }: { site: Site }) {
  const ask = useSiteDialog();
  if (!mayChange(site)) return <Say icon={Package} title="There are no releases yet">Releases appear here after the first files are published.</Say>;
  return <Say icon={Package} title="There are no releases yet" actions={<Button type="button" onClick={() => ask({ kind: "publish" })}><Upload aria-hidden />Publish files…</Button>}>Each time files are published or changed, the site gets a release. You can return to a release later.</Say>;
}

function OnlineNow({ rows }: { rows: ReactNode[] }) {
  if (rows.length === 0) return null;
  return (
    <section className="grid gap-2" aria-labelledby="online-now">
      <h2 id="online-now" className="text-base font-semibold">Online now</h2>
      <ul className="rounded-md border bg-card px-1">{rows}</ul>
    </section>
  );
}

function Narrow({ site, list, state, onState }: ListedProps & { site: Site }) {
  // The files of a release are only searched for somebody who may read them.
  const words = site.permissions.manage ? "Search notes, files and people" : "Search notes and people";
  return (
    <div className="flex flex-wrap items-center gap-2">
      <SearchInput type="search" className="min-w-55 flex-1 md:max-w-80" placeholder={words} aria-label={words} value={state.q} maxLength={200} onChange={(e) => onState({ ...state, q: e.target.value, page: 1 })} />
      <Choose label="Environment" all="All environments" filter="environment" options={list.choices("environment", (v) => `Were in ${v}`)} state={state} onState={onState} />
      <Choose label="Published by" all="All people" filter="person" options={list.choices("person")} state={state} onState={onState} />
      <Choose label="Files" all="Kept and deleted" filter="state" options={list.choices("state", (v) => STATES[v])} state={state} onState={onState} />
    </div>
  );
}
