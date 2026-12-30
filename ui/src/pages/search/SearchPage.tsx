import { useState } from "react";
import { ArrowRight, AtSign, ChevronDown, Layers, Lock, Search, TriangleAlert } from "lucide-react";
import { MIN_SEARCH_LEN, useSearch } from "@/api/portal/hooks";
import type { SearchHit, SearchResponse } from "@/api/portal/types";
import { AttributeChips, FilterRefused } from "@/components/attributes/AttributeChips";
import { AttributeFilter } from "@/components/attributes/AttributeFilter";
import { useAttributeParam } from "@/components/attributes/attributeTerms";
import type { Action } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { LoadingRows, Note, Say } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { useOwnHeading } from "@/lib/pageHeading";
import { isRefUrn } from "@/lib/entityRefs";
import { refOf } from "@/lib/refScheme";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { cn } from "@/lib/utils";
import { useAuthStore } from "@/stores/auth";
import { bestCount, bestFirst, countedBy, hiddenCount, hitHref, hitKey, hitWords, matchedIn, sayHowMany, sayMissing, withKnown } from "./hits";
import { hitKind, KIND_GROUPS, kindOf, SEARCH_KINDS } from "./kinds";
import { PORTAL, type Place } from "./places";
import { Card, copy, ResultRow } from "./ResultRow";
import { useMatchingPlaces } from "./usePlaces";

const MOST = 50;
/** The places of the portal, among the types of an address: `?kind=portal`. */
const IN_PORTAL = "portal";
const NO_PLACES: Place[] = [];
const nameOf = (kind: string) => (kind === IN_PORTAL ? PORTAL : kindOf(kind).many);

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
  if (!portal.search) return <NoSearch words={words} onNavigate={onNavigate} />;
  return <Results key={words} words={words} onNavigate={onNavigate} />;
}

/** What matches the words and the attributes: places of the portal, and items of every type or of one. */
function useResults(words: string, terms: string[], kind: string) {
  const attributes = terms.length > 0 ? terms : undefined;
  const matching = useMatchingPlaces(words);
  // A place of the portal has no attributes.
  const places = attributes ? NO_PLACES : matching;
  const ran = [...words].length >= MIN_SEARCH_LEN || terms.length > 0;
  return { places, ran, ...useFound(words, attributes, kind) };
}

/** The items of every type, and of the one chosen. */
function useFound(words: string, attributes: string[] | undefined, kind: string) {
  const ofItems = kind !== "" && kind !== IN_PORTAL;
  const all = useSearch(words, { limit: MOST, attributes });
  const one = useSearch(ofItems ? words : "", { limit: MOST, attributes: ofItems ? attributes : undefined, sources: [kind] });
  if (!ofItems) return { ofItems, shown: all, counted: all.data };
  // A kind whose words alone were compared keeps what the first search found of it.
  if (one.noMeaning) return { ofItems, shown: { ...one, data: withKnown(one.data, all.data, kind) }, counted: all.data };
  return { ofItems, shown: one, counted: one.isFetching ? all.data : countedBy(all.data, one.data, kind) };
}

/** What was searched for, in words. */
const headingOf = (words: string, attributes: number) => (words ? `“${words}”` : attributes > 1 ? "All items with these attributes" : "All items with this attribute");

function Results({ words, onNavigate }: { words: string; onNavigate: (path: string) => void }) {
  useOwnHeading();
  const [terms, setTerms] = useAttributeParam();
  const [kind, setKind] = useKind();
  const [choosing, setChoosing] = useState(false);
  const { places, ofItems, counted, shown, ran } = useResults(words, terms, kind);
  const choose = (next: string) => {
    setKind(next);
    setChoosing(false);
  };
  if (!ran) return <NothingAsked filter={<AttributeFilter terms={terms} onChange={setTerms} />} />;
  const kinds = <Kinds found={counted} places={places.length} chosen={kind} onChoose={choose} />;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-6 lg:grid-cols-[13.5rem_minmax(0,1fr)]">
      <aside aria-label="Types" className="max-lg:hidden">{kinds}</aside>
      <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-3.5">
        <div>
          <h1 className="line-clamp-3 text-xl font-semibold wrap-anywhere">{headingOf(words, terms.length)}</h1>
          <p role="status" className="text-muted-foreground">{summary(shown.isPending, shown.data, kind, places.length)}</p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button type="button" variant="outline" className="lg:hidden" aria-haspopup="dialog" onClick={() => setChoosing(true)}><Layers aria-hidden />{kind ? nameOf(kind) : "All types"}<ChevronDown aria-hidden /></Button>
          <AttributeFilter terms={terms} onChange={setTerms} />
          <AttributeChips terms={terms} onChange={setTerms} />
        </div>
        {!ofItems && <InPortal places={places} words={words} onNavigate={onNavigate} />}
        {kind !== IN_PORTAL && <Body besides={kind === "" && places.length > 0} found={shown.data} pending={shown.isPending} looking={shown.isFetching} missing={sayMissing(shown)} error={shown.error} words={words} filters={terms.length} kind={kind} onKind={setKind} onUnfilter={() => setTerms([])} onRetry={() => void shown.refetch()} onNavigate={onNavigate} />}
      </div>
      <Sheet kind="small" open={choosing} onClose={() => setChoosing(false)} title="Types" startAt="title">{kinds}</Sheet>
    </div>
  );
}

/** The places of the portal that fit, before every item (#3640). */
function InPortal({ places, words, onNavigate }: { places: Place[]; words: string; onNavigate: (path: string) => void }) {
  if (places.length === 0) return null;
  return (
    <Card label={PORTAL} title={PORTAL}>
      {places.map((p) => <ResultRow key={`${p.path} ${p.label}`} icon={p.icon} name={p.label} detail={p.where} words={words} href={p.path} onNavigate={onNavigate} />)}
    </Card>
  );
}

/** Some personas have the portal's sections without search across them. They find its places. */
function NoSearch({ words, onNavigate }: { words: string; onNavigate: (path: string) => void }) {
  useOwnHeading();
  const places = useMatchingPlaces(words);
  if (places.length > 0) {
    return (
      <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-3.5">
        <div>
          <h1 className="line-clamp-3 text-xl font-semibold wrap-anywhere">“{words}”</h1>
          <p role="status" className="text-muted-foreground">{sayHowMany(places.length)}. Your permissions do not include search in items.</p>
        </div>
        <InPortal places={places} words={words} onNavigate={onNavigate} />
      </div>
    );
  }
  return (
    <>
      <h1 className="sr-only">Search</h1>
      <Say icon={Lock} title="Search is not available">Your permissions do not include search. You can still search by name in each section.</Say>
    </>
  );
}

/** How many there are of what is shown: places of the portal at once, items when they were counted. */
function summary(pending: boolean, found: SearchResponse | undefined, kind: string, places: number): string {
  if (kind === IN_PORTAL) return `${places} in ${PORTAL}`;
  if (pending) return "Searching…";
  if (!found) return kind ? "" : sayHowMany(places);
  if (!kind) return sayHowMany(places, matchedIn(found));
  const { n, more } = matchedIn(found);
  return `${more ? `More than ${n}` : n} in ${kindOf(kind).many}`;
}

function NothingAsked({ filter }: { filter: React.ReactNode }) {
  return (
    <>
      <h1 className="sr-only">Search</h1>
      <Say icon={Search} title="Search the portal" actions={filter}>
        Enter a name or a few words in the search box, or select an attribute.
      </Say>
    </>
  );
}

/** All types there is, with how many match. What has none is there, and off. */
function Kinds({ found, places, chosen, onChoose }: { found?: SearchResponse; places: number; chosen: string; onChoose: (kind: string) => void }) {
  const count = (source: string) => found?.coverage.find((c) => c.source === source);
  const extra = (found?.coverage ?? []).filter((c) => !SEARCH_KINDS.some((k) => k.source === c.source)).map((c) => kindOf(c.source));
  const kinds = [...SEARCH_KINDS, ...extra];
  const groups = [...new Set([...KIND_GROUPS, ...extra.map((k) => k.group)])];
  const items = found && matchedIn(found);
  return (
    <div className="grid content-start gap-2.5">
      <div className="grid gap-px">
        <KindRow icon={Search} label="All" on={!chosen} figure={items && figure(places + items.n, items.more)} onClick={() => onChoose("")} />
        <KindRow icon={ArrowRight} label={PORTAL} on={chosen === IN_PORTAL} off={places === 0} figure={String(places)} onClick={() => onChoose(IN_PORTAL)} />
      </div>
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
    <Button
      type="button"
      variant="ghost"
      wrap
      aria-current={on ? "true" : undefined}
      aria-disabled={off || undefined}
      onClick={off ? undefined : onClick}
      className={cn(
        "w-full justify-start gap-2 px-1.5 py-1 font-normal max-md:min-h-12 md:min-h-8",
        off && "text-muted-foreground hover:bg-transparent active:bg-transparent aria-disabled:opacity-100",
        on && "bg-selected font-medium text-link hover:bg-selected",
      )}
    >
      <Icon aria-hidden />
      <span className="min-w-0 flex-1">{label}</span>
      {count !== undefined && <span className="text-muted-foreground tabular-nums">{count}</span>}
    </Button>
  );
}

interface BodyProps {
  /** There are places of the portal above. */
  besides: boolean;
  found?: SearchResponse;
  pending: boolean;
  /** More results may come. */
  looking: boolean;
  /** Which types did not answer, in a sentence, "" when all did. */
  missing: string;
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
  // Nothing was found only when everything answered.
  if (hits.length === 0 && p.looking) return <LoadingRows rows={6} />;
  const missing = p.looking ? "" : p.missing;
  return (
    <>
      {missing && <Missing said={missing} onRetry={p.onRetry} />}
      <Hits hits={hits} none={!p.besides && !missing} {...p} />
      <Hidden found={p.found} />
    </>
  );
}

function Hits({ hits, none, ...p }: BodyProps & { hits: SearchHit[]; none: boolean }) {
  if (hits.length === 0) return none ? <None {...p} /> : null;
  return p.kind ? <OneKind hits={hits} {...p} /> : <EveryKind hits={hits} {...p} />;
}

function Missing({ said, onRetry }: { said: string; onRetry: () => void }) {
  return <Note title={said}><Button variant="link" className="h-auto px-0" onClick={onRetry}>Try again</Button></Note>;
}

function Down({ onRetry, onNavigate }: Pick<BodyProps, "onRetry" | "onNavigate">) {
  return (
    <Say error icon={TriangleAlert} title="Search is currently unavailable" actions={<><Button onClick={onRetry}>Try again</Button><Button variant="outline" onClick={() => onNavigate("/assets")}>Go to Assets</Button></>}>
      You can still search by name in each section.
    </Say>
  );
}

function noneTitle(words: string, filters: number): string {
  if (filters === 0) return `No results for “${words}”`;
  const all = filters > 1 ? `all ${filters} attributes` : "this attribute";
  return words ? `No results for “${words}” with ${all}` : `No items with ${all}`;
}

function None({ words, filters, kind, onKind, onUnfilter }: BodyProps) {
  const several = filters > 1;
  const ways = [
    filters > 0 && <Button key="filter" variant="outline" onClick={onUnfilter}>{several ? "Clear filters" : "Clear filter"}</Button>,
    kind && <Button key="kind" variant="outline" onClick={() => onKind("")}>Search all types</Button>,
  ].filter(Boolean);
  return (
    <Say icon={Search} title={noneTitle(words, filters)} actions={ways.length > 0 && ways}>
      {several ? "Results must have all selected attributes." : filters === 0 && "Try fewer or different words."}
    </Say>
  );
}

/** What matches and cannot be opened: how many, and in the service's words why and who can help. */
function Hidden({ found }: { found?: SearchResponse }) {
  const n = hiddenCount(found);
  if (n === 0) return null;
  return (
    <Note title={<span className="inline-flex items-center gap-1.5"><Lock aria-hidden className="size-4" />{n} more {n === 1 ? "matches, but you do not have access to it" : "match, but you do not have access to them"}</span>}>
      {found?.withheld_notice}
    </Note>
  );
}

const OF_EACH = 4;

function EveryKind({ hits, found, words, onKind, onNavigate }: BodyProps & { hits: SearchHit[] }) {
  const best = bestCount(hits);
  const rest = hits.slice(best);
  const sources = [...new Set(rest.map((h) => h.source))];
  return (
    <>
      <Card label="Best matches" title="Best matches">{hits.slice(0, best).map((h) => <Hit key={hitKey(h)} hit={h} words={words} onNavigate={onNavigate} />)}</Card>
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

function OneKind({ hits, found, kind, words, missing, onNavigate }: BodyProps & { hits: SearchHit[] }) {
  const total = found?.coverage.find((c) => c.source === kind);
  const more = !missing && total && (total.matched > hits.length || total.matched_capped);
  return (
    <>
      <Card label={kindOf(kind).many}>{hits.map((h) => <Hit key={hitKey(h)} hit={h} words={words} onNavigate={onNavigate} />)}</Card>
      {more && <p className="text-muted-foreground">The best {hits.length} are shown. Add more words to narrow the results.</p>}
    </>
  );
}

/** What a result is, and when it was found without the words, that it was. */
function detailOf(hit: SearchHit, one: string, opens: boolean): string {
  const what = opens ? one : `${one}, which has no page`;
  return hit.match === "meaning" ? `Close in meaning · ${what}` : what;
}

function Hit({ hit, words, onNavigate }: { hit: SearchHit; words: string; onNavigate: (path: string) => void }) {
  const isAdmin = useAuthStore((s) => s.isAdmin());
  const href = hitHref(hit, isAdmin);
  const { icon, one } = hitKind(hit);
  return <ResultRow icon={icon} {...hitWords(hit)} detail={detailOf(hit, one, Boolean(href))} words={words} href={href} actions={reference(hit)} onNavigate={onNavigate} />;
}

/** The kinds a reference names by their id. What is in the catalog is its own reference. */
const REFERENCED: Partial<Record<string, string>> = { assets: "asset", prompts: "prompt", scripts: "script", resources: "resource", knowledge_pages: "knowledge_page", collections: "collection", projects: "project", sites: "site", applications: "application" };

function reference(hit: SearchHit): Action[] {
  const type = REFERENCED[hit.source];
  const ref = type ? refOf(type, hit.ref) : isRefUrn(hit.ref) ? hit.ref : undefined;
  return ref ? [{ id: "ref", label: "Copy reference", icon: AtSign, hint: "Paste it into a chat to point the assistant to this item", onSelect: () => copy(ref) }] : [];
}
