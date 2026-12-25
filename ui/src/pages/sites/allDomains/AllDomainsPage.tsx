import { useState } from "react";
import { Link2, Plus } from "lucide-react";

import { useAnyDomain, useAnyDomains, type AnyDomain, type AnyDomains } from "@/api/sites/domains";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Button } from "@/components/ui/button";
import { ListPage } from "@/components/ui/list";
import type { ListFilter } from "@/components/ui/list-filters";
import { ListSheet } from "@/components/ui/list-sheet";
import type { ListState } from "@/lib/list";
import { useIsMobile } from "@/hooks/useIsMobile";
import { useListAddress, type OpenRow } from "@/lib/useListAddress";
import { sayCount } from "@/lib/values";
import { useLook } from "../domains/CheckAgain";
import { KIND_WORDS } from "../domains/domainWords";
import type { Navigate } from "../words";
import { AddAnyDomainSheet } from "./AddAnyDomainSheet";
import { AnyDomainPanel } from "./AnyDomainPanel";
import { columns } from "./columns";
import { Missing } from "./Missing";
import { RemoveAnyDomain } from "./RemoveAnyDomain";
import { addressRow, domainRow, wholeList, type RowDoing } from "./rows";
import { NOUNS, OPEN_WORDS, type Show } from "./words";


/** Which of the three lists is shown. It is no filter: each has rows and columns of its own. */
function useShow(currentPath: string, onNavigate: Navigate, state: ListState) {
  const [route = "", search = ""] = currentPath.split("#")[0]!.split("?");
  const addresses = new URLSearchParams(search).get("show") === "addresses";
  const show: Show = addresses ? "addresses" : state.filters.attention?.[0] === "yes" ? "attention" : "all";
  const { attention, ...filters } = state.filters;
  const go = (next: Show) => onNavigate(`${route}${{ all: "", attention: "?f.attention=yes", addresses: "?show=addresses" }[next]}`, { replace: true });
  const withShow = (next: ListState): ListState => ({ ...next, filters: { ...next.filters, attention: attention ?? [] } });
  return { show, addresses, shown: { ...state, filters }, go, withShow };
}

const EMPTY: Record<Show, [string, string]> = {
  all: ["No domains yet", "With a domain such as shop.example.com, people can open a site or an application at an address of your organization."],
  attention: ["All domains work", "Domains with a problem, and domains whose certificate expires soon, are listed here."],
  addresses: ["No site has an address yet", "A site gets its addresses when someone creates it, once the domain that all sites share is set."],
};

function filtersOf(list: ReturnType<typeof useAnyDomains>, addresses: boolean): ListFilter[] {
  const own: ListFilter[] = [
    { id: "status", label: "Status", options: list.choices("status", (v) => KIND_WORDS[v as keyof typeof KIND_WORDS]) },
    { id: "opens", label: "Opens", options: list.choices("opens", (v) => (v === "site" ? "A site" : "An application")) },
    { id: "access", label: "Who can open it", options: list.choices("access", (v) => OPEN_WORDS[v as AnyDomain["access"]]) },
  ];
  return [
    ...(addresses ? [] : own),
    { id: "environment", label: "Environment", options: list.choices("environment") },
    { id: "added_by", label: "Added by", options: list.choices("added_by") },
    { id: "added", label: "Added", kind: "days", options: list.choices("added") },
  ];
}

function Parts({ data, show, onShow }: { data?: AnyDomains; show: Show; onShow: (show: Show) => void }) {
  const phone = useIsMobile();
  if (!data || data.domains + data.addresses === 0) return null;
  const parts: [Show, string, number][] = [["all", "Domains", data.domains], ["attention", phone ? "Attention" : "Needs attention", data.need_attention], ["addresses", phone ? "Addresses" : "Site addresses", data.addresses]];
  return <SegmentedControl label="Which addresses" value={show} onChange={onShow} options={parts.map(([value, words, n]) => ({ value, label: `${words} ${sayCount(n)}`, text: `${words} ${sayCount(n)}` }))} />;
}

/** One domain beside the list. A link can name one that is on another page. */
function Beside({ list, open, onRemove, onNavigate }: { list: ReturnType<typeof useAnyDomains>; open: OpenRow; onRemove: (d: AnyDomain) => void; onNavigate: Navigate }) {
  const id = open.id!;
  const here = list.rows.find((d) => d.hostname === id);
  const far = useAnyDomain(here ? null : id);
  const one = here ?? far.data;
  const missing = far.isError ? "failed" : far.data === null ? "gone" : "loading";
  return (
    <ListSheet id={id} icon={Link2} title={id} what="This domain" load={one ? undefined : missing} onAgain={() => void far.refetch()} onClose={open.onClose}>
      {one && <AnyDomainPanel domain={one} addressesKnown={list.query.data?.addresses_known} onRemove={() => onRemove(one)} onNavigate={onNavigate} />}
    </ListSheet>
  );
}

const OF_DOMAINS = { nameLabel: "Domain", searchLabel: "Search domains", startSort: { key: "status", dir: "asc" as const } };
const OF_ADDRESSES = { nameLabel: "Address", searchLabel: "Search site addresses", startSort: { key: "name", dir: "asc" as const }, intro: "Every site gets these addresses by itself. Visitors must sign in there." };

/** The domains of every site and application, and the addresses that sites get by themselves (#3453). */
export function AllDomainsPage({ currentPath, onNavigate }: { currentPath: string; onNavigate: Navigate }) {
  const [state, onState, open] = useListAddress(currentPath, onNavigate);
  const { show, addresses, shown, go, withShow } = useShow(currentPath, onNavigate, state);
  const list = useAnyDomains(state, addresses);
  const { data } = list.query;
  const [adding, setAdding] = useState(false);
  const [removing, setRemoving] = useState<AnyDomain | null>(null);
  const look = useLook();
  const doing: RowDoing = { onNavigate, onRemove: setRemoving, look, open };
  return (
    <>
      <ListPage
        {...list}
        {...(addresses ? OF_ADDRESSES : OF_DOMAINS)}
        all={data && { all: data.domains, attention: data.need_attention, addresses: data.addresses }[show]}
        title="Domains"
        nouns={NOUNS[show]}
        icon={Link2}
        state={shown}
        onState={(next) => onState(withShow(next))}
        ranked={false}
        wraps
        columns={columns(addresses, list.nameOf)}
        rowOf={(d) => (addresses ? addressRow(d, onNavigate) : domainRow(d, doing))}
        open={open.id}
        parts={<Parts data={data} show={show} onShow={go} />}
        filters={filtersOf(list, addresses)}
        more={wholeList(list, state, addresses, onNavigate)}
        action={<Button type="button" onClick={() => setAdding(true)}><Plus aria-hidden />Add domain</Button>}
        notes={data && !addresses && <Missing record={data.record_known} addresses={data.addresses_known} onNavigate={onNavigate} />}
        emptyTitle={EMPTY[show][0]}
        empty={EMPTY[show][1]}
      />
      {open.id && !addresses && <Beside list={list} open={open} onRemove={setRemoving} onNavigate={onNavigate} />}
      {adding && <AddAnyDomainSheet onClose={() => setAdding(false)} onAdded={(host) => { setAdding(false); onNavigate(`/admin/domains?open=${encodeURIComponent(host)}`); }} />}
      {removing && <RemoveAnyDomain domain={removing} onClose={() => setRemoving(null)} onRemoved={() => { setRemoving(null); if (open.id === removing.hostname) open.onClose(); }} />}
    </>
  );
}
