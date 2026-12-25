import { GitBranch } from "lucide-react";

import { useBranchList, type BranchRow } from "@/api/sites/branches";
import { DEV, environmentOf, mayChange, type Site } from "@/api/sites/site";
import { Marked } from "@/components/patterns/Marked";
import { Pager } from "@/components/patterns/Pager";
import { SearchInput } from "@/components/patterns/SearchInput";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Button } from "@/components/ui/button";
import { Loading, LoadingRows, NotLoaded, Say } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import type { ListState } from "@/lib/list";
import { useListAddress } from "@/lib/useListAddress";
import { plural, sayCount } from "@/lib/values";
import { useSiteDialog, type SitePageProps } from "../frame/dialogs";
import { PersonName } from "../frame/SiteHead";
import { PageLink, Quiet } from "../parts";
import { quoted, toSite, type Navigate } from "../words";

/** So many can be read without a search. */
const FEW = 8;
const SEARCH = "Search names, descriptions, owners";

/** A branch starts from files that were published. */
const canStart = (site: Site) => mayChange(site) && Boolean(environmentOf(site, DEV)?.release);

/** The branches of a site, those still worked on first (#3393). */
export function BranchesPage({ site, location, onNavigate }: SitePageProps) {
  const [state, onState] = useListAddress(location, onNavigate);
  const ask = useSiteDialog();
  const chosen = state.filters.state?.[0] ?? "open";
  const list = useBranchList(site.name, { ...state, filters: { ...state.filters, state: [chosen] } });
  const { data } = list.query;
  if (!data) return list.query.isError ? <NotLoaded what="The branches" onRetry={() => void list.query.refetch()} /> : <Loading label="Loading the branches"><LoadingRows rows={6} /></Loading>;
  const add = canStart(site) ? <Button type="button" onClick={() => ask({ kind: "branch" })}><GitBranch aria-hidden />New branch…</Button> : undefined;
  if (data.all === 0) {
    return <Say icon={GitBranch} title="There are no branches yet" actions={add ?? <Quiet>Publish files to the site first. Then you can make a branch of it.</Quiet>}>A branch is a separate copy of this site, for a change that takes weeks, such as a new design. The site stays as it is until you release the branch. For a small change, use dev.</Say>;
  }
  const which = chosen === "open" ? "open" : "ended";
  return (
    <section className="grid grid-cols-[minmax(0,1fr)] gap-3" aria-labelledby="branches">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 id="branches" className="text-base font-semibold">Branches</h2>
        {add}
      </div>
      <p className="text-muted-foreground">A branch is a separate copy of this site, for a change that takes weeks. The site stays as it is until you release the branch.</p>
      <Narrow data={data} which={which} state={state} onState={onState} />
      <Found rows={list.rows} which={which} find={state.q.trim()} onNavigate={onNavigate} />
      {data.total > data.per_page && <Pager page={state.page} perPage={data.per_page} total={data.total} onPage={(page) => onState({ ...state, page })} />}
    </section>
  );
}

type Which = "open" | "ended";
type Answered = NonNullable<ReturnType<typeof useBranchList>["query"]["data"]>;

function Narrow({ data, which, state, onState }: { data: Answered; which: Which; state: ListState; onState: (state: ListState) => void }) {
  const q = state.q.trim();
  // While something is searched, the counts would be those of the search.
  const words = (word: string, value: Which) => (q ? word : `${word} ${sayCount(data.filters.state?.find((c) => c.value === value)?.count ?? 0)}`);
  const show = (value: Which) => onState({ ...state, q: "", page: 1, filters: { ...state.filters, state: value === "open" ? [] : [value] } });
  return (
    <div className="flex flex-wrap items-center gap-2">
      <SegmentedControl label="Which branches" value={which} onChange={show} options={[{ value: "open", label: "Open", text: words("Open", "open") }, { value: "ended", label: "Ended", text: words("Ended", "ended") }]} />
      {(data.total > FEW || q) && <SearchInput type="search" className="min-w-55 flex-1 md:max-w-80" placeholder={SEARCH} aria-label={SEARCH} value={state.q} maxLength={200} onChange={(e) => onState({ ...state, q: e.target.value, page: 1 })} />}
    </div>
  );
}

const NONE: Record<Which, string> = { open: "No branch is open.", ended: "No branch has ended yet." };

function Found({ rows, which, find, onNavigate }: { rows: BranchRow[]; which: Which; find: string; onNavigate: Navigate }) {
  if (rows.length === 0) return <p role="status">{find ? `No branch matches ${quoted(find)}.` : NONE[which]}</p>;
  return <ul aria-label={which === "open" ? "Open branches" : "Ended branches"} className="rounded-md border bg-card">{rows.map((b) => <Row key={b.name} branch={b} find={find} onNavigate={onNavigate} />)}</ul>;
}

function Row({ branch: b, find, onNavigate }: { branch: BranchRow; find: string; onNavigate: Navigate }) {
  return (
    <li className="grid gap-x-6 gap-y-1 border-b px-4 py-3 last:border-b-0 md:grid-cols-[minmax(0,2fr)_minmax(0,2fr)_minmax(0,1fr)]">
      <div className="grid min-w-0 content-start gap-0.5">
        <PageLink to={toSite(b.name)} onNavigate={onNavigate} className="justify-self-start font-semibold"><span className="wrap-anywhere"><Marked text={b.name} find={find} /></span></PageLink>
        <span className="line-clamp-3 wrap-anywhere">{b.description ? <Marked text={b.description} find={find} /> : <Quiet>No description</Quiet>}</span>
      </div>
      <div className="grid min-w-0 content-start gap-0.5">
        <State branch={b} />
        <Quiet>Started <When at={b.created_at} /> from {b.started_from === "empty" ? "an empty site" : `${b.started_from}, release ${sayCount(b.start_release ?? 0)}`}</Quiet>
      </div>
      <Quiet className="min-w-0">Owner<span className="md:hidden">: </span><span className="wrap-anywhere md:block"><PersonName email={b.owner_email} /></span></Quiet>
    </li>
  );
}

/** What was done in the branch so far, or how it ended. */
function State({ branch: b }: { branch: BranchRow }) {
  if (b.status === "open") return <span>{b.releases === 0 || !b.last_release_at ? "No release yet" : <>{plural(b.releases, "release")}, the last one <When at={b.last_release_at} /></>}</span>;
  const when = b.ended_at && <>, <When at={b.ended_at} /></>;
  return <span>{b.status === "released" ? <>Released as release {sayCount(b.released ?? 0)}{when}</> : <>Closed without a release{when}</>}</span>;
}
