import { useState } from "react";
import { Share2 } from "lucide-react";

import { idOfEntry, useAccessList, type AccessEntry } from "@/api/sites/access";
import type { Site, SiteFacts } from "@/api/sites/site";
import { Pager } from "@/components/patterns/Pager";
import { SearchInput } from "@/components/patterns/SearchInput";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import type { ListFilter } from "@/components/ui/list-filters";
import { Loading, LoadingRows, NotLoaded, Note } from "@/components/ui/say";
import { isNarrowed, type ListState } from "@/lib/list";
import { useListAddress } from "@/lib/useListAddress";
import { plural, sayCount } from "@/lib/values";
import { FilterBar } from "../FilterBar";
import { useSiteDialog, type SitePageProps } from "../frame/dialogs";
import { PersonName } from "../frame/SiteHead";
import { Quiet } from "../parts";
import { AccessRow, type RowAct } from "./AccessRow";
import { ChangeAccessSheet } from "./ChangeAccessSheet";
import { CheckPersonSheet } from "./CheckPersonSheet";
import { RemoveAccessSheet } from "./RemoveAccessSheet";
import { sayOpeners } from "./sayOpeners";

/** So many are found without a search. */
const FEW = 8;
const SEARCH = "Search people, personas and projects";
const STATES: Record<string, string> = { not_signed_in: "Has not signed in yet", external: "Outside the organization", closed: "Account closed" };
const LEVELS: Record<string, string> = { manage: "Can manage", view: "Can view" };

type Open = { is: "change" | "remove"; entry: AccessEntry } | { is: "check"; email?: string };

/** Who can open a site and who can change it, and why (#3396). */
export function AccessPage(props: SitePageProps) {
  const { site, facts, location, onNavigate } = props;
  const [state, onState] = useListAddress(location, onNavigate);
  const [open, setOpen] = useState<Open | null>(null);
  const ask = useSiteDialog();
  const list = useAccessList(site.name, state);
  const { data } = list.query;
  if (list.query.isError && !data) return <NotLoaded what="The access list" onRetry={() => void list.query.refetch()} />;
  if (!data) return <Loading label="Loading the access list"><LoadingRows rows={8} /></Loading>;
  const act = (what: RowAct, entry: AccessEntry) => {
    if (what === "owner") return ask({ kind: "about" });
    setOpen(what === "check" ? { is: "check", email: entry.email } : { is: what, entry });
  };
  return (
    <>
      <Openers site={site} facts={facts} />
      <section className="grid grid-cols-[minmax(0,1fr)] gap-3" aria-labelledby="site-access">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h2 id="site-access" className="text-base font-semibold">Everyone with access <Quiet className="font-normal">{sayCount(data.all)}</Quiet></h2>
          <span className="flex flex-wrap gap-2">
            <Button type="button" variant="outline" onClick={() => setOpen({ is: "check" })}>Check access…</Button>
            <Button type="button" onClick={() => ask({ kind: "share" })}><Share2 aria-hidden />Share…</Button>
          </span>
        </div>
        <Narrow list={list} state={state} onState={onState} />
        {data.total === 0
          ? <p>No results. People can also have access through a team or a persona. Use “Check access” to look up a person.</p>
          : <ul aria-labelledby="site-access" className="rounded-md border bg-card">{list.rows.map((e) => <AccessRow key={idOfEntry(e)} site={site} entry={e} onAct={act} />)}</ul>}
        {data.total > data.per_page && <Pager page={state.page} perPage={data.per_page} total={data.total} onPage={(page) => onState({ ...state, page })} />}
        <Below site={site} all={data.all} />
      </section>
      {open && <Window site={site} open={open} onClose={() => setOpen(null)} onShare={(person) => { setOpen(null); ask({ kind: "share", person }); }} />}
    </>
  );
}

function Window({ site, open, onClose, onShare }: { site: Site; open: Open; onClose: () => void; onShare: (person: { email: string; name: string }) => void }) {
  if (open.is === "check") return <CheckPersonSheet site={site} email={open.email} onClose={onClose} onShare={onShare} />;
  return open.is === "change" ? <ChangeAccessSheet site={site} entry={open.entry} onClose={onClose} /> : <RemoveAccessSheet site={site} entry={open.entry} onClose={onClose} />;
}

/** The ways to find somebody in a long list, and how many are closed out already. */
function Narrow({ list, state, onState }: { list: ReturnType<typeof useAccessList>; state: ListState; onState: (state: ListState) => void }) {
  const narrowed = isNarrowed(state);
  const { all, total, filters: counts } = list.query.data!;
  const closed = narrowed ? 0 : (counts.state?.find((c) => c.value === "closed")?.count ?? 0);
  const filters: ListFilter[] = [
    { id: "level", label: "Access", options: list.choices("level", (v) => LEVELS[v]) },
    { id: "environment", label: "Environment", options: list.choices("environment", (v) => `Can open ${v}`) },
    { id: "state", label: "Account", options: list.choices("state", (v) => STATES[v]) },
  ];
  return (
    <>
      {closed > 0 && <Closed count={closed} onShow={() => onState({ ...state, filters: { state: ["closed"] }, page: 1 })} />}
      {(all > FEW || narrowed) && (
        <FilterBar filters={filters} state={state} onState={onState}>
          <SearchInput type="search" className="min-w-55 flex-1 max-md:basis-full md:max-w-80" placeholder={SEARCH} aria-label={SEARCH} value={state.q} maxLength={120} onChange={(e) => onState({ ...state, q: e.target.value, page: 1 })} />
        </FilterBar>
      )}
      {narrowed && <p role="status" className="text-muted-foreground">{sayCount(total)} of {sayCount(all)}</p>}
    </>
  );
}

function Closed({ count, onShow }: { count: number; onShow: () => void }) {
  const [has, who, whose, them] = count === 1 ? ["has a closed account", "This person", "this", "the entry"] : ["have closed accounts", "They", "their", "them"];
  return (
    <Note tone="warn" title={`${plural(count, "person", "people")} with access ${has}.`}>
      {who} cannot sign in. You can remove {whose} access. <Button type="button" variant="link" className="px-1" onClick={onShow}>Show {them}</Button>
    </Note>
  );
}

function Below({ site, all }: { site: Site; all: number }) {
  return (
    <>
      {all === 1 && <p>No one else has access yet.{site.environments.some((e) => e.public_domains.length > 0) && " Public domains are open to everyone."}</p>}
      <p className="text-muted-foreground">Administrators can open and manage every site.{!site.permissions.own && <> Only the owner, <PersonName email={site.owner_email} />, or an administrator can change who manages this site.</>}</p>
    </>
  );
}

/** One sentence for each environment. */
function Openers({ site, facts }: { site: Site; facts?: SiteFacts }) {
  return (
    <SectionCard title="Visibility by environment">
      <ul className="divide-y">
        {site.environments.map((e) => (
          <li key={e.name} className="grid gap-x-4 gap-y-0.5 py-2 first:pt-0 last:pb-0 md:grid-cols-[minmax(6rem,1fr)_minmax(0,5fr)]">
            <b className="font-semibold wrap-anywhere">{e.name}</b>
            <span className="wrap-anywhere">{sayOpeners(e, facts)}</span>
          </li>
        ))}
      </ul>
    </SectionCard>
  );
}
