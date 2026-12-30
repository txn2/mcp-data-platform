import { useState } from "react";
import { ArrowLeft, Check, ChevronRight, X } from "lucide-react";

import { useFilterGroups, type AttributeDefinition, type AttributeGroup, type AttributeKind } from "@/api/portal/hooks/attributes";
import { SearchInput } from "@/components/patterns/SearchInput";
import { Button } from "@/components/ui/button";
import { Say } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { sayTotal, type Nouns } from "@/lib/list";
import { cn } from "@/lib/utils";
import { attributeRef, KINDS } from "./attributeFormat";
import { AttributeTermForm } from "./AttributeTermForm";
import { findAttribute, MAX_TERMS, parseTerm, termText, withTerm } from "./attributeTerms";
import { ManagersLock } from "./ManagersLock";

// The filter for what the things in a list hold (#3156, #3157), where the
// server takes one condition an attribute. The attributes offered are the ones
// the server lets this person filter by. It stays open, so several can be set
// in one go.

interface Props {
  /** Whether the reader may filter by what only managers see. Left out where that differs from one thing in the list to another. */
  manages?: boolean;
  /** What the list holds. Without it, the attributes of every kind are offered. */
  kind?: AttributeKind;
  terms: string[];
  onChange: (terms: string[]) => void;
  /** What the page calls the things, where that is not the kind's own name. */
  nouns?: Nouns;
  /** How many the list has now. */
  total?: number;
}

export function AttributeFilter(props: Props) {
  const [open, setOpen] = useState(false);
  const hides = props.manages === false;
  const groups = (useFilterGroups(props.kind).data ?? []).map((g) => (hides ? { ...g, attributes: g.attributes.filter((a) => a.visibility !== "managers") } : g)).filter((g) => g.attributes.length > 0);
  const used = props.terms.length;
  if (groups.length === 0 && used === 0) return null;
  return (
    <>
      <Button type="button" variant="outline" aria-haspopup="dialog" data-attribute-filter className={cn(used > 0 && "border-primary bg-selected")} onClick={() => setOpen(true)}>
        Attributes
        {used > 0 && <span className="rounded-full bg-primary px-1.5 text-xs font-semibold text-primary-foreground">{used}<span className="sr-only"> chosen</span></span>}
      </Button>
      {open && <TermSheet {...props} groups={groups} onClose={() => setOpen(false)} />}
    </>
  );
}

/** What else the attributes offered can be of. */
const alsoOf = (kind: AttributeKind | undefined) => (kind === "project" || kind === "epic" ? "" : kind === "work_item" ? " or of its epic" : " or of its project");

const nounsOf = (kind: AttributeKind | undefined): Nouns => (kind ? [KINDS[kind].noun, KINDS[kind].nouns] : ["item", "items"]);

function sayShown(total: number | undefined, nouns: Nouns): string {
  if (total === undefined) return "Done";
  return total === 0 ? "No matches" : `Show ${sayTotal(total, nouns)}`;
}

function TermSheet({ kind, terms, onChange, nouns = nounsOf(kind), total, groups, onClose }: Props & { groups: AttributeGroup[]; onClose: () => void }) {
  const [chosen, setChosen] = useState("");
  const found = findAttribute(groups, chosen);
  return (
    <Sheet
      open
      onClose={onClose}
      dirty={false}
      startAt="title"
      title={found ? found.attribute.label : "Filter by attribute"}
      about={found ? found.group.label : `Attributes of the ${nouns[0]}${alsoOf(kind)}, such as a phase or a billing code`}
      footer={
        <>
          {terms.length > 0 && <Button type="button" variant="outline" onClick={() => onChange([])}>Clear all</Button>}
          <Button type="button" onClick={onClose}>{sayShown(total, nouns)}</Button>
        </>
      }
    >
      {found && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" onClick={() => setChosen("")}><ArrowLeft aria-hidden />All attributes</Button>}
      {terms.length > 0 && <InUse terms={terms} groups={groups} onChange={onChange} />}
      {found
        ? <AttributeTermForm key={found.ref} found={found} current={terms.map(parseTerm).find((t) => t.attribute === found.ref)} onApply={(t) => { onChange(withTerm(terms, t)); setChosen(""); }} />
        : <Names groups={groups} used={terms.map((t) => parseTerm(t).attribute)} onChoose={setChosen} />}
    </Sheet>
  );
}

function InUse({ terms, groups, onChange }: { terms: string[]; groups: AttributeGroup[]; onChange: (terms: string[]) => void }) {
  return (
    <ul aria-label="Attributes in use" className="flex flex-wrap gap-1.5">
      {terms.map((t, i) => {
        const text = termText(parseTerm(t), groups);
        return <li key={`${i}:${t}`} className="max-w-full"><Button type="button" variant="outline" aria-label={`Remove ${text}`} className="max-w-full" onClick={() => onChange(terms.filter((_, at) => at !== i))}><span className="truncate">{text}</span><X aria-hidden /></Button></li>;
      })}
    </ul>
  );
}

function Names({ groups, used, onChoose }: { groups: AttributeGroup[]; used: string[]; onChoose: (ref: string) => void }) {
  const [find, setFind] = useState("");
  const asked = find.trim().toLowerCase();
  const full = used.length >= MAX_TERMS;
  const shown = groups.map((g) => ({ ...g, attributes: g.attributes.filter((a) => `${a.label} ${g.label}`.toLowerCase().includes(asked)) })).filter((g) => g.attributes.length > 0);
  return (
    <>
      <SearchInput type="search" aria-label="Search attributes" placeholder="Search attributes" value={find} onChange={(e) => setFind(e.target.value)} />
      {full && <p className="text-muted-foreground">{MAX_TERMS} are already in use. Remove one to add another.</p>}
      {shown.map((g) => (
        <section key={g.key} aria-label={g.label}>
          <h3 className="font-semibold">{g.label}</h3>
          <ul>
            {g.attributes.map((a) => {
              const ref = attributeRef(g.key, a.key);
              return <Name key={ref} attribute={a} on={used.includes(ref)} full={full} onChoose={() => onChoose(ref)} />;
            })}
          </ul>
        </section>
      ))}
      {shown.length === 0 && <Say title={`No attributes match “${find.trim().slice(0, 40)}”`} small />}
    </>
  );
}

function Name({ attribute: a, on, full, onChoose }: { attribute: AttributeDefinition; on: boolean; full: boolean; onChoose: () => void }) {
  return (
    <li className="border-b last:border-b-0">
      <Button type="button" variant="ghost" wrap reason={full && !on ? "Remove another filter first." : undefined} className="w-full justify-start px-1 py-1.5 text-left" onClick={onChoose}>
        <span className="min-w-0 flex-1 wrap-anywhere">{a.label}{a.visibility === "managers" && <> <ManagersLock /></>}</span>
        {on && <span className="inline-flex items-center gap-1 text-xs"><Check aria-hidden className="size-3.5" />Active</span>}
        <ChevronRight aria-hidden />
      </Button>
    </li>
  );
}
