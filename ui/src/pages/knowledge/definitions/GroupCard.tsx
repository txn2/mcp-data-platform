import { useState } from "react";
import { Plus } from "lucide-react";

import type { DefinitionSummary } from "@/api/portal/catalog";
import type { OneDefinition } from "@/api/portal/hooks/definitions";
import { Button } from "@/components/ui/button";
import { markdownToPlainText } from "@/lib/markdownText";
import { byName } from "@/lib/sortByName";
import { short } from "../insights/words";
import { CountedTitle, FindAmong, ShowMore } from "../parts/CardParts";
import type { Navigate } from "../parts/KnowledgeFrame";
import { Lines, RefLink } from "../parts/RefLink";
import { Part } from "../parts/ThingPage";
import { newPath } from "./address";
import { sayInside, WORDS } from "./words";

const FIRST = 10;
const LINE = 110;

const isGroup = ({ kind }: DefinitionSummary) => kind === "glossary_node";
const plainOf = (entry: DefinitionSummary) => markdownToPlainText(entry.description);
const saysWhat = (entry: DefinitionSummary) => (isGroup(entry) ? sayInside(entry.children) || "Nothing in it" : short(plainOf(entry), LINE) || "Nothing written yet");
const holds = (entry: DefinitionSummary, typed: string) => `${entry.name} ${plainOf(entry)}`.toLowerCase().includes(typed);

function None({ all, writable }: { all: number; writable: boolean }) {
  if (all) return <p className="text-muted-foreground">Nothing by that name.</p>;
  return <p className="text-muted-foreground">{WORDS.glossary_node.none}{writable && " Add a term, or move one here from its own page."}</p>;
}

/** The groups and terms right in a group. */
export function GroupCard({ definition, onNavigate }: { definition: OneDefinition; onNavigate: Navigate }) {
  const [text, setText] = useState("");
  const [limit, setLimit] = useState(FIRST);
  const { writable } = definition;
  const children = [...(definition.children ?? [])].sort(byName((e: DefinitionSummary) => e.name));
  // Groups stand before terms.
  const all = [...children.filter(isGroup), ...children.filter((e) => !isGroup(e))];
  const found = all.filter((e) => holds(e, text.trim().toLowerCase()));
  const shown = found.slice(0, limit);
  const add = (kind: "glossary_term" | "glossary_node") => (
    <Button type="button" variant="link" className="max-md:min-w-11 px-0" aria-label={`New ${WORDS[kind].one} in this group`} onClick={() => onNavigate(newPath(kind, definition.reference))}><Plus aria-hidden />{WORDS[kind].One}</Button>
  );
  return (
    <Part title={<CountedTitle count={all.length} act={writable && <>{add("glossary_term")}{add("glossary_node")}</>}>In this group</CountedTitle>}>
      <FindAmong count={all.length} from={FIRST} value={text} onChange={setText} />
      {found.length === 0 && <None all={all.length} writable={writable} />}
      {shown.length > 0 && (
        <Lines label="In this group">
          {shown.map((entry) => (
            <li key={entry.reference} className="grid">
              <span><RefLink reference={entry.reference} name={entry.name} kind={entry.kind} onNavigate={onNavigate} /></span>
              <span className="text-xs text-muted-foreground wrap-anywhere">{saysWhat(entry)}</span>
            </li>
          ))}
        </Lines>
      )}
      <ShowMore shown={shown.length} total={found.length} onShow={setLimit} />
    </Part>
  );
}
