import { useState } from "react";
import { Copy, ExternalLink, FolderPlus, Globe, Layers, Lock, Plus } from "lucide-react";

import { useListViews } from "@/api/portal/hooks/listViews";
import { useSiteList, type SiteRow } from "@/api/sites/siteList";
import { AttributeChips } from "@/components/attributes/AttributeChips";
import { AttributeFilter } from "@/components/attributes/AttributeFilter";
import { byAttributes } from "@/components/attributes/termList";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { AddToProjectDialog } from "@/components/projects/AddToProjectDialog";
import type { Action } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { CheckField } from "@/components/ui/choice-field";
import { ListPage, type ListColumn, type ListRow } from "@/components/ui/list";
import { ListMenu } from "@/components/ui/list-menu";
import type { ListView } from "@/components/ui/list-views";
import { Note } from "@/components/ui/say";
import { externalLinkProps } from "@/lib/assetLinks";
import { copyText } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { EMPTY_LIST, type ListState } from "@/lib/list";
import { useListAddress } from "@/lib/useListAddress";
import { sayNumber } from "@/lib/values";
import { useAuthStore } from "@/stores/auth";
import { PageLink, Quiet, WebLink } from "../parts";
import { bareAddress, toSite, type Navigate } from "../words";
import { NewSiteSheet } from "./NewSiteSheet";
import { FILTER_WORDS, Noted, saidOf, sayStatus, UP_TO_DATE } from "./siteStatus";
import { SiteTile } from "./SiteTile";

const WHAT = "A site is a small website that this portal keeps online. You change it in one place, check it, and then show it to visitors.";
const OPEN_TO: Record<string, string> = { anyone: "Anyone", people: "People with access" };
const NO_ADDRESS = "No address for visitors yet";

/** The project whose heading a row stands under. */
interface Placed {
  site: SiteRow;
  group?: ListRow["group"];
}

function Status({ site, onNavigate }: { site: SiteRow; onNavigate: Navigate }) {
  const said = saidOf(site);
  if (said.length === 0) return <Quiet>{UP_TO_DATE}</Quiet>;
  return (
    <span className="flex min-w-0 items-center gap-1">
      <PageLink to={said[0]!.to} onNavigate={onNavigate}><Noted said={said[0]!} /></PageLink>
      {said.length > 1 && <ListMenu quiet label={`+${said.length - 1}`} said={`${said.length - 1} more for ${site.name}`} groups={[said.slice(1).map((s) => ({ id: s.text, label: s.text, icon: s.icon, onSelect: () => onNavigate(s.to) }))]} />}
    </span>
  );
}

const sayAddress = (s: SiteRow) => (s.address ? bareAddress(s.address) : NO_ADDRESS);
const sayRequests = (s: SiteRow) => {
  if (s.requests_24h === undefined) return "Not counted";
  return s.requests_24h ? sayNumber(s.requests_24h) : "None";
};
const sayProjects = (s: SiteRow) => s.projects.map((p) => p.name).join(", ") || "None";
const sayEnvironments = (s: SiteRow) => s.environments.map((e) => `${e.name} ${e.release || "empty"}`).join(", ");

const OpenTo = ({ site }: { site: SiteRow }) => {
  const Icon = site.open_to === "anyone" ? Globe : Lock;
  return <span className="inline-flex items-center gap-1.25 align-middle"><Icon aria-hidden className="size-3.5 shrink-0" />{OPEN_TO[site.open_to]}</span>;
};

const orQuiet = (text: string) => (text === "None" || text === "Not counted" ? <Quiet>{text}</Quiet> : text);

const columns = (onNavigate: Navigate, nameOf: (email: string) => string): ListColumn<Placed>[] => [
  { id: "status", label: "Status", text: (r) => sayStatus(r.site), cell: (r) => <Status site={r.site} onNavigate={onNavigate} />, width: 206, order: "amount" },
  { id: "address", label: "Address", text: (r) => sayAddress(r.site), cell: ({ site: s }) => (s.address ? <span className="flex min-w-0 items-center gap-1"><WebLink address={s.address} cut />{s.more_addresses > 0 && <Quiet>+{s.more_addresses}</Quiet>}</span> : <Quiet>{NO_ADDRESS}</Quiet>), width: 210, order: "text" },
  { id: "open_to", label: "Open to", text: (r) => OPEN_TO[r.site.open_to]!, cell: (r) => <OpenTo site={r.site} />, width: 156, order: "text" },
  { id: "requests", label: "Requests in 24 hours", text: (r) => sayRequests(r.site), cell: (r) => orQuiet(sayRequests(r.site)), width: 150, order: "amount", number: true },
  { id: "owner", label: "Owner", text: (r) => nameOf(r.site.owner_email), width: 126, order: "text" },
  { id: "projects", label: "Projects", text: (r) => sayProjects(r.site), cell: (r) => orQuiet(sayProjects(r.site)), width: 150 },
  { id: "environments", label: "Environments", text: (r) => sayEnvironments(r.site), width: 180, hidden: true },
  { id: "description", label: "Description", text: (r) => r.site.description || "None", cell: (r) => orQuiet(r.site.description || "None"), width: 240 },
];

const views = (me?: string): ListView[] => [
  ...(me ? [{ id: "mine", name: "My sites", look: { ...EMPTY_LIST, filters: { owner: [me] } } }] : []),
  { id: "anyone", name: "Open to anyone", look: { ...EMPTY_LIST, filters: { open_to: ["anyone"] } } },
];

/** The parts of the address that are the page's own: attributes, and the rows by project. */
function useOwnAddress(currentPath: string, onNavigate: Navigate) {
  const [route = "", search = ""] = currentPath.split("#")[0]!.split("?");
  const q = new URLSearchParams(search);
  const write = (change: (next: URLSearchParams) => void) => {
    const next = new URLSearchParams(search);
    change(next);
    next.delete("page");
    onNavigate(next.toString() ? `${route}?${next}` : route, { replace: true });
  };
  return {
    terms: q.getAll("attr"),
    grouped: q.get("group") === "project",
    onTerms: (terms: string[]) => write((next) => { next.delete("attr"); terms.forEach((t) => next.append("attr", t)); }),
    onGrouped: (on: boolean) => write((next) => (on ? next.set("group", "project") : next.delete("group"))),
  };
}

/** Which sites are shown, all or those with a problem, is no filter of its own. */
function split(state: ListState) {
  const { attention, ...filters } = state.filters;
  return { needs: attention?.[0] === "yes", shown: { ...state, filters }, withNeeds: (next: ListState, on: boolean): ListState => ({ ...next, filters: { ...next.filters, attention: on ? ["yes"] : [] } }) };
}

function placed(list: ReturnType<typeof useSiteList>, grouped: boolean, onAll: (project: string) => void): Placed[] {
  const groups = grouped ? list.query.data?.groups : undefined;
  if (!groups) return list.rows.map((site) => ({ site }));
  return groups.flatMap((g) => {
    const rest = g.total > g.items.length ? <Button type="button" variant="link" onClick={() => onAll(g.project_id || "none")}>Show all {sayNumber(g.total)}</Button> : null;
    const group = { id: g.project_id || "none", title: g.project || "Not in a project", note: <>{sayNumber(g.total)} {rest}</> };
    return g.items.map((site) => ({ site, group }));
  });
}

function NoDomain({ admin, onNavigate }: { admin: boolean; onNavigate: Navigate }) {
  return (
    <Note tone="warn" title="Sites do not have web addresses yet.">
      {admin ? "Set the domain that all sites share. Until then, a site opens only at a domain of its own. " : "A site opens only at a domain of its own. An administrator can set the domain that all sites share."}
      {admin && <PageLink to="/admin/settings/sites" onNavigate={onNavigate}>Set the domain</PageLink>}
    </Note>
  );
}

/** The menu, the picture and the line of a phone for each site. */
function rowsOf(list: ReturnType<typeof useSiteList>, onNavigate: Navigate, onAdd: (site: SiteRow) => void) {
  return ({ site: s, group }: Placed): ListRow => {
    const said = saidOf(s);
    const places = said.filter((x, i) => said.findIndex((y) => y.where === x.where) === i);
    return {
      id: group ? `${group.id}:${s.id}` : s.id, name: s.name, href: inBase(toSite(s.name)), onOpen: () => onNavigate(toSite(s.name)), mark: <SiteTile site={s} />, group,
      line: [...firstNote(said), sayAddress(s), list.nameOf(s.owner_email)],
      actions: [visits(s), places.map((x) => ({ id: x.where, label: `Open ${x.where}`, icon: Layers, onSelect: () => onNavigate(x.to) })), [{ id: "project", label: "Add to a project…", icon: FolderPlus, onSelect: () => onAdd(s) }]],
    };
  };
}

/** On a phone: the most serious one, and how many more there are. */
function firstNote(said: ReturnType<typeof saidOf>) {
  const [first] = said;
  if (!first) return [];
  return [<Noted key="status" said={{ ...first, text: said.length > 1 ? `${first.text} and ${said.length - 1} more` : first.text }} />];
}

function visits(s: SiteRow): Action[] {
  if (!s.address || !externalLinkProps(s.address).target) return [];
  return [
    { id: "visit", label: "Open the website", icon: ExternalLink, onSelect: () => void window.open(s.address, "_blank", "noopener") },
    { id: "address", label: "Copy the address of the website", icon: Copy, onSelect: () => copyText(s.address, "The address", `${bareAddress(s.address)} copied`) },
  ];
}

type Answered = NonNullable<ReturnType<typeof useSiteList>["query"]["data"]>;

function Parts({ data, needs, grouped, onNeeds, onGrouped }: { data?: Answered; needs: boolean; grouped: boolean; onNeeds: (on: boolean) => void; onGrouped: (on: boolean) => void }) {
  if (!data?.all) return null;
  const parts = [["all", `All ${sayNumber(data.all)}`], ["yes", `Needs attention ${sayNumber(data.need_attention)}`]] as const;
  return (
    <div className="flex flex-wrap items-center gap-x-5 gap-y-1">
      <SegmentedControl label="Show" value={needs ? "yes" : "all"} onChange={(v) => onNeeds(v === "yes")} options={parts.map(([value, text]) => ({ value, label: text, text }))} />
      <CheckField label="Group by project" value={grouped} onChange={onGrouped} />
    </div>
  );
}

function Notes({ data, terms, onTerms, onNavigate }: { data?: Answered; terms: string[]; onTerms: (terms: string[]) => void; onNavigate: Navigate }) {
  return (
    <>
      {data && !data.pages_domain && <NoDomain admin={data.admin} onNavigate={onNavigate} />}
      <AttributeChips kind="site" terms={terms} onChange={onTerms} />
      {(data?.removed_filters?.length ?? 0) > 0 && <Note tone="info">This link also asked for a project that you cannot open. The filter was removed, so more sites are shown.</Note>}
    </>
  );
}

/** Why the list is empty. */
function emptyWords(needs: boolean, create: boolean, onAll: () => void) {
  if (needs) return { emptyTitle: "No site needs attention", empty: <>All environments are online and all domains work. <Button type="button" variant="link" onClick={onAll}>Show all sites</Button></> };
  return { emptyTitle: "No sites yet", empty: create ? "Create a site, then upload its files, copy a website you already have, or ask an assistant to build one." : "Sites that others share with you appear here." };
}

/** Every site a person can open (#3378). */
export function SitesPage({ currentPath, onNavigate }: { currentPath: string; onNavigate: Navigate }) {
  const [state, onState] = useListAddress(currentPath, onNavigate);
  const { terms, grouped, onTerms, onGrouped } = useOwnAddress(currentPath, onNavigate);
  const { needs, shown, withNeeds } = split(state);
  const list = useSiteList(state, terms, grouped);
  const { data } = list.query;
  const ownViews = useListViews("sites", views(useAuthStore((s) => s.user?.email)));
  const [creating, setCreating] = useState(false);
  const [adding, setAdding] = useState<SiteRow | null>(null);
  const onShown = (next: ListState) => onState(withNeeds(next, needs));
  const onNeeds = (on: boolean) => onState(withNeeds({ ...shown, page: 1 }, on));
  const create = data?.can_create === true;
  const counts = { perPage: grouped ? Math.max(1, list.total) : list.perPage, all: needs ? data?.need_attention : list.all };
  return (
    <>
      <ListPage
        {...list}
        {...counts}
        rows={placed(list, grouped, (project) => onShown({ ...shown, page: 1, filters: { ...shown.filters, project: [project] } }))}
        title="Sites"
        nouns={["site", "sites"]}
        icon={Globe}
        intro={WHAT}
        state={shown}
        onState={onShown}
        startSort={{ key: "name", dir: "asc" }}
        ranked={false}
        wraps
        columns={columns(onNavigate, list.nameOf)}
        rowOf={rowsOf(list, onNavigate, setAdding)}
        searchLabel="Search by name, description, owner or domain"
        views={ownViews}
        parts={<Parts data={data} needs={needs} grouped={grouped} onNeeds={onNeeds} onGrouped={onGrouped} />}
        filters={[
          { id: "project", label: "Project", options: list.choices("project") },
          { id: "status", label: "Status", options: list.choices("status", (v) => FILTER_WORDS[v]) },
          { id: "open_to", label: "Open to", options: list.choices("open_to", (v) => OPEN_TO[v]) },
          { id: "owner", label: "Owner", options: list.choices("owner") },
        ]}
        tools={<AttributeFilter kind="site" terms={terms} onChange={onTerms} total={list.total} />}
        narrowedBy={byAttributes(terms, onTerms)}
        notes={<Notes data={data} terms={terms} onTerms={onTerms} onNavigate={onNavigate} />}
        action={create && <Button type="button" onClick={() => setCreating(true)}><Plus aria-hidden />New site</Button>}
        {...emptyWords(needs, create, () => onNeeds(false))}
      />
      {creating && <NewSiteSheet onClose={() => setCreating(false)} onNavigate={onNavigate} />}
      {adding && <AddToProjectDialog kind="site" items={[{ id: adding.id, name: adding.name }]} onClose={() => setAdding(null)} onNavigate={onNavigate} />}
    </>
  );
}
