import { ListFilter, Plus, Search as SearchIcon, TriangleAlert } from "lucide-react";

import type { FoundAnswer } from "@/api/portal/hooks/knowledgeSearch";
import { Button } from "@/components/ui/button";
import { Note, Say } from "@/components/ui/say";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { plural, sayCount } from "@/lib/values";
import { useAuthStore } from "@/stores/auth";
import type { Navigate } from "../parts/KnowledgeFrame";
import { newPagePath } from "../pages/address";
import { KIND } from "./kinds";
import type { Search } from "./useAsked";

const sum = (l: { matched: number }[]) => l.reduce((n, k) => n + k.matched, 0);

/** The kinds that the reader wants to see. */
const wanted = (answer: FoundAnswer, { asked }: Search) => answer.kinds.filter((k) => asked.kinds.length === 0 || asked.kinds.includes(k.kind));

const names = (kinds: { kind: keyof typeof KIND }[]) => {
  const all = kinds.map((k) => KIND[k.kind].many);
  return all.length < 2 ? (all[0] ?? "") : `${all.slice(0, -1).join(", ")} and ${all[all.length - 1]}`;
};

/** Results that the reader may not open: how many, of what, and who can help. */
export function Hidden({ answer, search, onNavigate }: { answer: FoundAnswer; search: Search; onNavigate: Navigate }) {
  const isAdmin = useAuthStore((s) => s.isAdmin());
  const kinds = wanted(answer, search).filter((k) => k.hidden > 0);
  const n = kinds.reduce((sumOf, k) => sumOf + k.hidden, 0);
  if (n === 0) return null;
  const more = answer.items.length > 0 ? " more" : "";
  return (
    <Note title={`${sayCount(n)}${more} ${n === 1 ? "result is" : "results are"} hidden because you do not have access.`}>
      {kinds.map((k) => `${sayCount(k.hidden)} in ${KIND[k.kind].many}`).join(", ")}. {n === 1 ? "It belongs to a connection" : "They belong to connections"} that are not included in your permissions.{" "}
      {isAdmin ? <Button type="button" variant="link" className="h-auto px-0" onClick={() => onNavigate("/admin/personas")}>Edit personas</Button> : "Contact an administrator for access."}
    </Note>
  );
}

/** Kinds that did not answer: what is missing, and that the rest is complete. */
export function NotSearched({ answer, search }: { answer: FoundAnswer; search: Search }) {
  const failed = wanted(answer, search).filter((k) => k.failed);
  if (failed.length === 0) return null;
  return (
    <Note tone="warn" title="Some types could not be searched.">
      {names(failed)} {failed.length === 1 && !KIND[failed[0]!.kind].many.endsWith("s") ? "is" : "are"} not included in the results.{" "}
      <Button type="button" variant="link" className="h-auto px-0" onClick={search.again}>Try again</Button>
    </Note>
  );
}

function reason(answer: FoundAnswer, search: Search): { title: string; text: string } {
  const { words, kinds, terms } = search.asked;
  const mine = wanted(answer, search);
  if (mine.some((k) => k.failed)) return { title: kinds.length ? "These types could not be searched" : `No results for “${words}” in the types that could be searched`, text: "Part of the search is unavailable, so results may be missing." };
  if (mine.some((k) => k.hidden)) return { title: "You do not have access to the matching results", text: "" };
  const others = sum(answer.kinds) - sum(mine);
  if (others > 0) return { title: words ? `No results for “${words}” of ${kinds.length === 1 ? "this type" : "these types"}` : "No results of this type have these attributes", text: `There ${others === 1 ? "is" : "are"} ${plural(others, "result")} of other types.` };
  const title = words ? `No results for “${words}”` : "No results with all of these attributes";
  if (terms.length > 0) return { title, text: "No results match these attributes. Remove them to see more results." };
  return { title, text: "Check the spelling, or try fewer or different words." };
}

/** What else can be done when nothing was found. */
function waysOn(answer: FoundAnswer, { asked, change, again }: Search, failed: boolean) {
  const elsewhere = sum(answer.kinds) > 0;
  return [
    failed && <Button key="again" type="button" onClick={again}>Try again</Button>,
    elsewhere && asked.kinds.length > 0 && <Button key="kinds" type="button" variant={failed ? "outline" : undefined} onClick={() => change({ kinds: [] })}>Show all types</Button>,
    asked.terms.length > 0 && <Button key="terms" type="button" variant="outline" onClick={() => change({ terms: [] })}><ListFilter aria-hidden />Clear attributes</Button>,
  ].filter(Boolean);
}

/** Nobody wrote about it, as far as this search can tell. */
const isNew = (answer: FoundAnswer, terms: string[], failed: boolean) => !failed && answer.hidden === 0 && terms.length === 0 && sum(answer.kinds) === 0;

/** Nothing was found: why, and what else can be done. */
export function NothingFound({ answer, search, onNavigate }: { answer: FoundAnswer; search: Search; onNavigate: Navigate }) {
  const writes = usePortalAccess().knowledge === "write";
  const { words, terms } = search.asked;
  const failed = wanted(answer, search).some((k) => k.failed);
  const { title, text } = reason(answer, search);
  const ways = waysOn(answer, search, failed);
  if (writes && isNew(answer, terms, failed)) ways.push(<Button key="new" type="button" variant="outline" onClick={() => onNavigate(newPagePath(words))}><Plus aria-hidden />Create a page</Button>);
  return <Say icon={SearchIcon} title={title} actions={ways.length > 0 && ways}>{text}</Say>;
}

/** The search did not answer at all. */
export function Down({ search }: { search: Search }) {
  const portal = usePortalAccess();
  return (
    <Say error icon={TriangleAlert} title="Search is currently unavailable" actions={<Button type="button" onClick={search.again}>Try again</Button>}>
      Try again in a moment. {portal.catalog === "none" ? "You can still open pages from the Pages tab." : "You can still open pages and the catalog from the tabs above."}
    </Say>
  );
}
