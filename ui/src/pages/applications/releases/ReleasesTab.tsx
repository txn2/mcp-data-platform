import { useNextRelease, useReleaseList, type NextRelease } from "@/api/applications/moves";
import { Pager } from "@/components/patterns/Pager";
import { SearchInput } from "@/components/patterns/SearchInput";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { Loading, NotLoaded, Note } from "@/components/ui/say";
import { useListAddress } from "@/lib/useListAddress";
import { plural } from "@/lib/values";
import { ChangeList, nextLines } from "../moves/Changes";
import { mayMove, type AppPage } from "../page/asks";
import { namedAutomations, pageOf, sentence } from "../words";
import { ReleaseRow } from "./ReleaseRow";

const SEARCH_FROM = 10;
const PER_PAGE = 20;

/** What has to be put right before anything can be released. */
function Blocking({ detail, id, go }: AppPage) {
  const blocking = (detail.findings ?? []).filter((f) => f.blocks);
  if (blocking.length === 0) return null;
  return (
    <Note tone="error" title={`Correct ${plural(blocking.length, "problem")} before you release`}>
      <ul className="mt-1 grid gap-1.5">
        {blocking.map((f) => (
          <li key={f.message}>
            {sentence(f.message)}
            <div className="flex flex-wrap gap-x-4">
              {namedAutomations(f).map(({ path, label }) => <Button key={path} type="button" variant="link" className="px-0" onClick={() => go(path)}>Open “{label}”</Button>)}
              <Button type="button" variant="link" className="px-0" onClick={() => go(pageOf(id, "flow", f.node ? `?show=${encodeURIComponent(f.node)}` : ""))}>Show it in the flow</Button>
            </div>
          </li>
        ))}
      </ul>
    </Note>
  );
}

/** How much would go out, and who can send it. */
function Waiting({ next, page }: { next: NextRelease; page: AppPage }) {
  const { id, go } = page;
  const { since, total, number, environment } = next;
  if (total === 0 && since) return <p className="text-muted-foreground">Nothing has changed since release {since}.</p>;
  if (total === 0) return <p className="text-muted-foreground">Add parts to the application, then release them together. <Button type="button" variant="link" size="text" onClick={() => go(pageOf(id, "parts"))}>Open Parts</Button></p>;
  return (
    <>
      <p>
        {since ? `${plural(total, "change")} since release ${since}. ` : `The first release will contain ${plural(total, "item")}. `}
        {mayMove(page, environment) ? `Release ${number} goes to ${environment}.` : "An administrator can make the release."}
      </p>
      <ChangeList label="Changes in the next release" lines={nextLines(next)} />
    </>
  );
}

/** What the next release brings, before anyone presses Release. */
function Coming(page: AppPage) {
  const { data, isError, refetch } = useNextRelease(page.id);
  return (
    <SectionCard title="Next release">
      <div className="grid grid-cols-[minmax(0,1fr)] gap-2.5">
        <Blocking {...page} />
        {data && <Waiting next={data} page={page} />}
        {!data && (isError ? <NotLoaded small what="The changes since the last release" onRetry={() => void refetch()} /> : <Loading />)}
      </div>
    </SectionCard>
  );
}

/** One page of the history. */
function Rows({ list, page, q, onClear }: { list: ReturnType<typeof useReleaseList>; page: AppPage; q: string; onClear: () => void }) {
  if (!list.query.data) return list.query.isError ? <NotLoaded what="The releases" onRetry={list.onAgain} /> : <Loading />;
  if (list.rows.length === 0) return <p className="text-muted-foreground">No release matches “{q}”. <Button type="button" variant="link" size="text" onClick={onClear}>Clear the search</Button></p>;
  return <ul aria-label="Releases" className="divide-y">{list.rows.map((r) => <ReleaseRow key={r.number} {...page} release={r} by={list.nameOf(r.created_by)} />)}</ul>;
}

function History({ currentPath, ...page }: AppPage & { currentPath: string }) {
  const [state, onState] = useListAddress(currentPath, page.go);
  const list = useReleaseList(page.id, state, PER_PAGE);
  const search = (q: string) => onState({ ...state, q, page: 1 });
  const { all = 0, total } = list;
  if (list.all === 0) return null;
  return (
    <SectionCard
      title={<>History {all > 0 && <span className="font-normal text-muted-foreground">{plural(all, "release")}</span>}</>}
      action={(all > SEARCH_FROM || state.q) && <SearchInput type="search" className="w-80 max-w-full" placeholder="Search number, note or person" aria-label="Search releases" value={state.q} maxLength={200} onChange={(e) => search(e.target.value)} />}
    >
      <div className="grid grid-cols-[minmax(0,1fr)] gap-2.5">
        <Rows list={list} page={page} q={state.q} onClear={() => search("")} />
        {total > PER_PAGE && <Pager page={state.page} perPage={PER_PAGE} total={total} failed={list.pageFailed} onPage={(n) => onState({ ...state, page: n })} />}
      </div>
    </SectionCard>
  );
}

/** What is waiting to go out, and everything that went out (#3375). */
export function ReleasesTab(props: AppPage & { currentPath: string }) {
  const { currentPath, ...page } = props;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-5">
      <Coming {...page} />
      <History {...page} currentPath={currentPath} />
    </div>
  );
}
