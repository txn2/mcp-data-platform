import { useState } from "react";
import { AtSign, ChevronDown, ExternalLink, Layers, Link as LinkIcon, Lock, Search, TriangleAlert } from "lucide-react";
import { MIN_SEARCH_LEN, useSearch } from "@/api/portal/hooks";
import type { SearchHit, SearchResponse } from "@/api/portal/types";
import { AttributeChips, FilterRefused } from "@/components/attributes/AttributeChips";
import { AttributeFilter } from "@/components/attributes/AttributeFilter";
import { useAttributeParam } from "@/components/attributes/attributeTerms";
import { Marked } from "@/components/patterns/Marked";
import { ActionMenu, type Action } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { LoadingRows, Note, Say } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { useOwnHeading } from "@/lib/pageHeading";
import { isRefUrn } from "@/lib/entityRefs";
import { refOf } from "@/lib/refScheme";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { plural } from "@/lib/values";
import { cn } from "@/lib/utils";
import { useAuthStore } from "@/stores/auth";
import { bestFirst, hiddenCount, hitHref, hitKey, hitWords } from "./hits";
import { hitKind, KIND_GROUPS, kindOf, SEARCH_KINDS } from "./kinds";

const MOST = 50;

/** wordsIn is what an address of this page searches for. */
const wordsIn = (location: string) => new URLSearchParams(location.split("#")[0]!.split("?")[1] ?? "").get("q")?.trim() ?? "";

function useKind(): [string, (kind: string) => void] {
  const [kind, setKind] = useState(() => new URLSearchParams(window.location.search).get("kind") ?? "");
  const choose = (next: string) => {
    const params = new URLSearchParams(window.location.search);
    if (next) params.set("kind", next);
    else params.delete("kind");
    window.history.replaceState(window.history.state, "", `${window.location.pathname}?${params.toString()}`);
    setKind(next);
  };
  return [kind, choose];
}

/** Everything that matches some words, an attribute, or both (#3291). The words, the kind and the attributes are in the address. */
export function SearchPage({ location, onNavigate }: { location: string; onNavigate: (path: string) => void }) {
  const words = wordsIn(location);
  const portal = usePortalAccess();
  if (!portal.search) return <NoSearch />;
  return <Results key={words} words={words} onNavigate={onNavigate} />;
}

function Results({ words, onNavigate }: { words: string; onNavigate: (path: string) => void }) {
  useOwnHeading();
  const [terms, setTerms] = useAttributeParam();
  const [kind, setKind] = useKind();
  const [choosing, setChoosing] = useState(false);
  const attributes = terms.length > 0 ? terms : undefined;
  const all = useSearch(words, { limit: MOST, attributes });
  const one = useSearch(kind ? words : "", { limit: MOST, attributes: kind ? attributes : undefined, sources: [kind] });
  const shown = kind ? one : all;
  const ran = [...words].length >= MIN_SEARCH_LEN || terms.length > 0;
  const choose = (next: string) => {
    setKind(next);
    setChoosing(false);
  };
  if (!ran) return <NothingAsked filter={<AttributeFilter terms={terms} onChange={setTerms} />} />;
  const kinds = <Kinds found={all.data} chosen={kind} onChoose={choose} />;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-6 lg:grid-cols-[13.5rem_minmax(0,1fr)]">
      <aside aria-label="Kinds" className="max-lg:hidden">{kinds}</aside>
      <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-3.5">
        <div>
          <h1 className="line-clamp-3 text-xl font-semibold wrap-anywhere">{words ? `“${words}”` : terms.length > 1 ? "Everything with these attributes" : "Everything with this attribute"}</h1>
          <p role="status" className="text-muted-foreground">{summary(shown.isPending, shown.data, kind)}</p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button type="button" variant="outline" className="lg:hidden" aria-haspopup="dialog" onClick={() => setChoosing(true)}><Layers aria-hidden />{kind ? kindOf(kind).many : "Every kind"}<ChevronDown aria-hidden /></Button>
          <AttributeFilter terms={terms} onChange={setTerms} />
          <AttributeChips terms={terms} onChange={setTerms} />
        </div>
        <Body found={shown.data} pending={shown.isPending} error={shown.error} words={words} filters={terms.length} kind={kind} onKind={setKind} onUnfilter={() => setTerms([])} onRetry={() => void shown.refetch()} onNavigate={onNavigate} />
      </div>
      <Sheet kind="small" open={choosing} onClose={() => setChoosing(false)} title="Kinds" startAt="title">{kinds}</Sheet>
    </div>
  );
}

/** Some personas have the portal's sections without search across them. */
function NoSearch() {
  useOwnHeading();
  return (
    <>
      <h1 className="sr-only">Search</h1>
      <Say icon={Lock} title="You cannot search inside items">Your persona does not include it. Each section still has its own list, where you can find items by name.</Say>
    </>
  );
}

function summary(pending: boolean, found: SearchResponse | undefined, kind: string): string {
  if (pending) return "Searching…";
  if (!found) return "";
  const { n, more } = matched(found);
  const count = more ? `More than ${n}` : String(n);
  return kind ? `${count} in ${kindOf(kind).many}` : more ? `${count} results` : plural(n, "result");
}

/** How many match in all, and whether the service stopped counting. */
function matched(found: SearchResponse) {
  return { n: found.coverage.reduce((sum, c) => sum + c.matched, 0), more: found.coverage.some((c) => c.matched_capped) };
}

function NothingAsked({ filter }: { filter: React.ReactNode }) {
  return (
    <>
      <h1 className="sr-only">Search</h1>
      <Say icon={Search} title="What are you looking for?" actions={filter}>
        Type a name, or a few words about it, in the search box. Two letters are enough. Or look for everything with a certain attribute.
      </Say>
    </>
  );
}

/** Every kind there is, with how many match. What has none is there, and off. */
function Kinds({ found, chosen, onChoose }: { found?: SearchResponse; chosen: string; onChoose: (kind: string) => void }) {
  const count = (source: string) => found?.coverage.find((c) => c.source === source);
  const extra = (found?.coverage ?? []).filter((c) => !SEARCH_KINDS.some((k) => k.source === c.source)).map((c) => kindOf(c.source));
  const kinds = [...SEARCH_KINDS, ...extra];
  const groups = [...new Set([...KIND_GROUPS, ...extra.map((k) => k.group)])];
  return (
    <div className="grid content-start gap-2.5">
      <KindRow icon={Search} label="Everything" on={!chosen} figure={found && figure(matched(found).n, matched(found).more)} onClick={() => onChoose("")} />
      {groups.map((g) => (
        <div key={g} role="group" aria-label={g} className="grid gap-px">
          <h2 className="px-1.5 pt-1.5 pb-0.5 text-xs font-semibold text-muted-foreground">{g}</h2>
          {kinds.filter((k) => k.group === g).map((k) => {
            const c = count(k.source);
            return <KindRow key={k.source} icon={k.icon} label={k.many} on={chosen === k.source} off={Boolean(found) && !c?.matched} figure={found && figure(c?.matched ?? 0, c?.matched_capped)} onClick={() => onChoose(k.source)} />;
          })}
        </div>
      ))}
    </div>
  );
}

const figure = (n: number, more?: boolean) => (more ? `${n}+` : String(n));

function KindRow({ icon: Icon, label, on, off, figure: count, onClick }: { icon: typeof Search; label: string; on: boolean; off?: boolean; figure?: string; onClick: () => void }) {
  return (
    <button
      type="button"
      aria-current={on ? "true" : undefined}
      aria-disabled={off || undefined}
      onClick={off ? undefined : onClick}
      className={cn(
        "flex min-h-8 w-full items-center gap-2 rounded-md px-1.5 text-left outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:-outline-offset-2 focus-visible:outline-ring max-md:min-h-12",
        off ? "cursor-default text-muted-foreground" : "cursor-pointer hover:bg-accent",
        on && "bg-selected font-medium text-link",
      )}
    >
      <Icon aria-hidden className="size-4 shrink-0" />
      <span className="min-w-0 flex-1">{label}</span>
      {count !== undefined && <span className="text-muted-foreground tabular-nums">{count}</span>}
    </button>
  );
}

interface BodyProps {
  found?: SearchResponse;
  pending: boolean;
  error: Error | null;
  words: string;
  filters: number;
  kind: string;
  onKind: (kind: string) => void;
  onUnfilter: () => void;
  onRetry: () => void;
  onNavigate: (path: string) => void;
}

function Body(p: BodyProps) {
  if (p.pending) return <LoadingRows rows={6} />;
  if (p.error) return p.filters > 0 ? <FilterRefused error={p.error} nouns="results" /> : <Down onRetry={p.onRetry} onNavigate={p.onNavigate} />;
  const hits = bestFirst(p.found);
  return (
    <>
      {hits.length === 0 ? <None {...p} /> : p.kind ? <OneKind hits={hits} {...p} /> : <EveryKind hits={hits} {...p} />}
      <Hidden found={p.found} />
    </>
  );
}

function Down({ onRetry, onNavigate }: Pick<BodyProps, "onRetry" | "onNavigate">) {
  return (
    <Say error icon={TriangleAlert} title="Search does not work just now" actions={<><Button onClick={onRetry}>Try again</Button><Button variant="outline" onClick={() => onNavigate("/assets")}>Go to Assets</Button></>}>
      Nothing is lost. Every section still has its own list, where you can find items by name.
    </Say>
  );
}

function noneTitle(words: string, filters: number): string {
  if (filters === 0) return `Nothing you can open matches “${words}”`;
  const all = filters > 1 ? `all ${filters} attributes` : "this attribute";
  return words ? `Nothing matches “${words}” with ${all}` : `Nothing has ${all}`;
}

function None({ words, filters, kind, onKind, onUnfilter }: BodyProps) {
  const several = filters > 1;
  const ways = [
    filters > 0 && <Button key="filter" variant="outline" onClick={onUnfilter}>{several ? "Take them all out" : "Take out the filter"}</Button>,
    kind && <Button key="kind" variant="outline" onClick={() => onKind("")}>Look in everything</Button>,
  ].filter(Boolean);
  return (
    <Say icon={Search} title={noneTitle(words, filters)} actions={ways.length > 0 && ways}>
      {several ? "A result must have every one of them." : filters === 0 && "Try fewer words, or another word for it."}
    </Say>
  );
}

/** What matches and cannot be opened: how many, and in the service's words why and who can help. */
function Hidden({ found }: { found?: SearchResponse }) {
  const n = hiddenCount(found);
  if (n === 0) return null;
  return (
    <Note title={<span className="inline-flex items-center gap-1.5"><Lock aria-hidden className="size-4" />{n} more {n === 1 ? "matches, but you cannot open it" : "match, but you cannot open them"}</span>}>
      {found?.withheld_notice}
    </Note>
  );
}

function Card({ title, all, onAll, label, children }: { title?: string; label: string; all?: string; onAll?: () => void; children: React.ReactNode }) {
  return (
    <section aria-label={label} className="rounded-md border bg-card">
      {title && (
        <div className="flex min-h-10 items-center justify-between gap-2 px-3.5 pt-1.5">
          <h2 className="font-semibold">{title}</h2>
          {all && <Button variant="link" className="px-0" onClick={onAll}>{all}</Button>}
        </div>
      )}
      <ul className="divide-y">{children}</ul>
    </section>
  );
}

const BEST = 3;
const OF_EACH = 4;

function EveryKind({ hits, found, words, onKind, onNavigate }: BodyProps & { hits: SearchHit[] }) {
  const rest = hits.slice(BEST);
  const sources = [...new Set(rest.map((h) => h.source))];
  return (
    <>
      <Card label="Best matches" title="Best matches">{hits.slice(0, BEST).map((h) => <Hit key={hitKey(h)} hit={h} words={words} onNavigate={onNavigate} />)}</Card>
      {sources.map((source) => {
        const total = found?.coverage.find((c) => c.source === source);
        const many = kindOf(source).many;
        return (
          <Card key={source} label={`More in ${many}`} title={`More in ${many}`} all={total && total.matched > OF_EACH ? `Show all ${figure(total.matched, total.matched_capped)}` : undefined} onAll={() => onKind(source)}>
            {rest.filter((h) => h.source === source).slice(0, OF_EACH).map((h) => <Hit key={hitKey(h)} hit={h} words={words} onNavigate={onNavigate} />)}
          </Card>
        );
      })}
    </>
  );
}

function OneKind({ hits, found, kind, words, onNavigate }: BodyProps & { hits: SearchHit[] }) {
  const total = found?.coverage.find((c) => c.source === kind);
  const more = total && (total.matched > hits.length || total.matched_capped);
  return (
    <>
      <Card label={kindOf(kind).many}>{hits.map((h) => <Hit key={hitKey(h)} hit={h} words={words} onNavigate={onNavigate} />)}</Card>
      {more && <p className="text-muted-foreground">The best {hits.length} are shown. Add a word to find the rest.</p>}
    </>
  );
}

const inBase = (href: string) => import.meta.env.BASE_URL.replace(/\/+$/, "") + href;

function Hit({ hit, words, onNavigate }: { hit: SearchHit; words: string; onNavigate: (path: string) => void }) {
  const isAdmin = useAuthStore((s) => s.isAdmin());
  const href = hitHref(hit, isAdmin);
  const { name, more } = hitWords(hit);
  const kind = hitKind(hit);
  const inside = (
    <>
      <kind.icon aria-hidden className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
      <span className="min-w-0 flex-1">
        <span className="line-clamp-2 font-medium wrap-anywhere"><Marked text={name} find={words} /></span>
        <span className="block text-xs text-muted-foreground">{kind.one}{!href && ", which has no page of its own"}</span>
        {more && <span className="line-clamp-2 text-soft-foreground wrap-anywhere"><Marked text={more} find={words} /></span>}
      </span>
    </>
  );
  const row = "flex min-w-0 flex-1 items-start gap-2.5 px-3.5 py-2.5 max-md:min-h-13";
  return (
    <li className="flex items-start gap-1 pr-1.5">
      {href ? (
        <a
          href={inBase(href)}
          className={cn(row, "rounded-md outline-none hover:bg-accent focus-visible:outline-2 focus-visible:outline-solid focus-visible:-outline-offset-2 focus-visible:outline-ring")}
          onClick={(e) => {
            if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
            e.preventDefault();
            onNavigate(href);
          }}
        >
          {inside}
        </a>
      ) : <div className={row}>{inside}</div>}
      <span className="pt-1.5"><ActionMenu label={`More about ${name}`} groups={[actions(hit, href)]} /></span>
    </li>
  );
}

/** The kinds a reference names by their id. What is in the catalog is its own reference. */
const REFERENCED: Partial<Record<string, string>> = { assets: "asset", prompts: "prompt", scripts: "script", resources: "resource", knowledge_pages: "knowledge_page" };

function actions(hit: SearchHit, href: string | undefined): Action[] {
  const copy = (text: string) => void navigator.clipboard?.writeText(text);
  const type = REFERENCED[hit.source];
  const reference = type ? refOf(type, hit.ref) : isRefUrn(hit.ref) ? hit.ref : undefined;
  return [
    ...(href
      ? [
          { id: "tab", label: "Open in a new tab", icon: ExternalLink, onSelect: () => void window.open(inBase(href), "_blank", "noopener") },
          { id: "link", label: "Copy the link", icon: LinkIcon, onSelect: () => copy(new URL(inBase(href), window.location.origin).href) },
        ]
      : []),
    ...(reference ? [{ id: "ref", label: "Copy the reference", icon: AtSign, hint: "Paste it into a chat, so the assistant opens exactly this item", onSelect: () => copy(reference) }] : []),
  ];
}
