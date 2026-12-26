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
      {kinds.map((k) => `${sayCount(k.hidden)} in ${KIND[k.kind].many}`).join(", ")}. {n === 1 ? "It belongs to a connection" : "They belong to connections"} that your persona does not include.{" "}
      {isAdmin ? <Button type="button" variant="link" className="h-auto px-0" onClick={() => onNavigate("/admin/personas")}>Change it in Personas</Button> : "An administrator can change that."}
    </Note>
  );
}

/** Kinds that did not answer: what is missing, and that the rest is complete. */
export function NotSearched({ answer, search }: { answer: FoundAnswer; search: Search }) {
  const failed = wanted(answer, search).filter((k) => k.failed);
  if (failed.length === 0) return null;
  return (
    <Note tone="warn" title="Some kinds could not be searched.">
      {names(failed)} {failed.length === 1 && !KIND[failed[0]!.kind].many.endsWith("s") ? "is" : "are"} missing here. The rest is complete.{" "}
      <Button type="button" variant="link" className="h-auto px-0" onClick={search.again}>Try again</Button>
    </Note>
  );
}

function reason(answer: FoundAnswer, search: Search): { title: string; text: string } {
  const { words, kinds, terms } = search.asked;
  const mine = wanted(answer, search);
  if (mine.some((k) => k.failed)) return { title: kinds.length ? "These kinds could not be searched" : `Nothing fits “${words}” in what could be searched`, text: "A part of the search did not answer, so nobody knows whether something there fits." };
  if (mine.some((k) => k.hidden)) return { title: "You do not have access to the matching results", text: "" };
  const others = sum(answer.kinds) - sum(mine);
  if (others > 0) return { title: words ? `Nothing of ${kinds.length === 1 ? "this kind" : "these kinds"} fits “${words}”` : "Nothing of this kind has these attributes", text: `There ${others === 1 ? "is" : "are"} ${plural(others, "result")} of other kinds.` };
  const title = words ? `Nothing you may open fits “${words}”` : "Nothing you may open has all of these attributes";
  if (terms.length > 0) return { title, text: "No results match these attributes. Remove them to see more results." };
  return { title, text: "Check the spelling, or try fewer words or another word for it. You can also ask your assistant." };
}

/** What else can be done when nothing was found. */
function waysOn(answer: FoundAnswer, { asked, change, again }: Search, failed: boolean) {
  const elsewhere = sum(answer.kinds) > 0;
  return [
    failed && <Button key="again" type="button" onClick={again}>Try again</Button>,
    elsewhere && asked.kinds.length > 0 && <Button key="kinds" type="button" variant={failed ? "outline" : undefined} onClick={() => change({ kinds: [] })}>Show all kinds</Button>,
    asked.terms.length > 0 && <Button key="terms" type="button" variant="outline" onClick={() => change({ terms: [] })}><ListFilter aria-hidden />Search without the attributes</Button>,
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
  if (writes && isNew(answer, terms, failed)) ways.push(<Button key="new" type="button" variant="outline" onClick={() => onNavigate(newPagePath(words))}><Plus aria-hidden />Write a page about it</Button>);
  return <Say icon={SearchIcon} title={title} actions={ways.length > 0 && ways}>{text}</Say>;
}

/** The search did not answer at all. */
export function Down({ search }: { search: Search }) {
  const portal = usePortalAccess();
  return (
    <Say error icon={TriangleAlert} title="The search does not work just now" actions={<Button type="button" onClick={search.again}>Try again</Button>}>
      It did not answer. Your words are still in the box. {portal.catalog === "none" ? "Pages can still be opened from the tab above." : "Pages and the catalog can still be opened from the tabs above."}
    </Say>
  );
}
