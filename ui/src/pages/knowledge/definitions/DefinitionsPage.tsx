import type { ReactNode } from "react";
import { Plus } from "lucide-react";

import type { DefinitionKind } from "@/api/portal/catalog";
import { useDefinitionList, type DefinitionRow } from "@/api/portal/hooks/definitions";
import { useListViews } from "@/api/portal/hooks/listViews";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Button } from "@/components/ui/button";
import { ListPage, type ListColumn, type ListFilter, type ListRow } from "@/components/ui/list";
import { Gap, When } from "@/components/ui/values";
import { inBase } from "@/lib/inApp";
import type { ListState } from "@/lib/list";
import { markdownToPlainText } from "@/lib/markdownText";
import { soon } from "@/lib/soon";
import { cn } from "@/lib/utils";
import { useListAddress } from "@/lib/useListAddress";
import { CatalogFrame } from "../parts/CatalogFrame";
import { partLabel, thingPath, type CatalogPart } from "../parts/catalogPlaces";
import type { KnowledgePageProps } from "../parts/KnowledgeFrame";
import { short } from "../insights/words";
import { glossaryPath, newIn, newPath, showsGroups } from "./address";
import { NewDefinition } from "./DefinitionWriting";
import { useDefinitionActions, useDefinitionMenu } from "./useDefinitionActions";
import { sayInside, sayPlaces, WORDS } from "./words";

const NOTHING = "No description";
const LINE = 110;

/** What a list shows: the glossary has two, its words and its groups. */
interface Shown {
  kind: DefinitionKind;
  /** A search in the glossary finds both. */
  kinds: DefinitionKind[];
  /** "Term or group" */
  One: string;
  one: string;
  many: string;
}

const KIND_OF: Partial<Record<CatalogPart, DefinitionKind>> = { tags: "tag", domains: "domain", "data-products": "data_product" };

function shownIn(part: CatalogPart, state: ListState, groups: boolean): Shown {
  const kind = KIND_OF[part] ?? (groups ? "glossary_node" : "glossary_term");
  if (kind === "glossary_term" && state.q.trim()) return { kind, kinds: ["glossary_term", "glossary_node"], One: "Term or group", one: "term or group", many: "terms and groups" };
  const { One, one, many } = WORDS[kind];
  return { kind, kinds: [kind], One, one, many };
}

const meaningOf = (r: DefinitionRow) => markdownToPlainText(r.description).trim() || NOTHING;
const usesOf = (r: DefinitionRow) => (r.kind === "glossary_node" ? sayInside(r.children) : sayPlaces(r)) || NOT_USED;
const NOT_USED = "Not used";
const pathOf = (r: DefinitionRow) => r.path.join(" › ") || "None";
const quiet = (text: string, nothing: string) => (text === nothing ? <Gap kind="none">{text}</Gap> : <bdi>{text}</bdi>);

function columnsOf({ kind, kinds }: Shown): ListColumn<DefinitionRow>[] {
  const group = kind === "glossary_node";
  const uses = { cell: (r: DefinitionRow) => quiet(usesOf(r), NOT_USED), text: usesOf, width: 180, order: "amount" as const };
  const heading = kinds.length > 1 ? "Used in or contains" : WORDS[kind].tables ? "Tables" : "Used in";
  return [
    { id: "meaning", label: kind === "glossary_term" ? "Meaning" : "Description", text: meaningOf, cell: (r) => quiet(meaningOf(r), NOTHING), width: 300 },
    ...(group || kind === "glossary_term" ? [{ id: "group", label: group ? "Parent group" : "Group", text: pathOf, cell: (r: DefinitionRow) => quiet(pathOf(r), "None"), width: 160 }] : []),
    group ? { id: "children", label: "Contains", ...uses } : { id: "used", label: heading, ...uses },
    { id: "changed", label: "Changed", text: (r) => r.changed_at, cell: (r) => (r.changed_at ? <When at={r.changed_at} /> : <Gap kind="none">No changes</Gap>), width: 110, order: "time" },
  ];
}

type Choices = ReturnType<typeof useDefinitionList>["choices"];
const MEANINGS: Record<string, string> = { written: "Has a description", nothing: NOTHING };

function filtersOf({ kind }: Shown, choices: Choices): ListFilter[] {
  const tables = WORDS[kind].tables;
  const used: Record<string, string> = tables ? { yes: "Has tables", no: "Has no tables" } : { yes: "Used", no: NOT_USED };
  return [
    ...(kind === "glossary_term" ? [{ id: "group", label: "Group", options: choices("group", (v) => (v === "" ? "No group" : undefined)) }] : []),
    { id: "meaning", label: "Description", options: choices("meaning", (v) => MEANINGS[v]) },
    ...(kind === "glossary_node" ? [] : [{ id: "used", label: tables ? "Tables" : "Used", options: choices("used", (v) => used[v]) }]),
    { id: "changed_by", label: "Changed by", options: choices("changed_by", (v) => (v === "" ? "Not changed yet" : undefined)) },
    { id: "changed", label: "Changed", kind: "days" as const, options: [] },
  ];
}

const EMPTY: Record<DefinitionKind, string> = {
  glossary_term: "Define the business terms your organization uses, such as “Net sales: sales minus returns and discounts, before tax”. Assistants use these definitions when they answer questions.",
  glossary_node: "Groups organize terms by subject, such as Finance.",
  tag: "Create a tag, then add it to tables and columns.",
  domain: "Create a domain, then add tables to it.",
  data_product: "Create a data product, then add tables to it.",
};

function NewButtons({ kind, glossary, onNavigate, first, className }: { kind: DefinitionKind; glossary: boolean; onNavigate: KnowledgePageProps["onNavigate"]; className?: string; /** Nothing is there yet, so only what this list holds is offered. */ first?: boolean }) {
  const to = (k: DefinitionKind, plain: boolean) => <Button type="button" className={cn(className, plain && "max-md:hidden")} variant={plain ? "outline" : "default"} onClick={() => onNavigate(newPath(k))}><Plus aria-hidden />New {WORDS[k].one}</Button>;
  if (!glossary) return to(kind, false);
  if (first && kind === "glossary_node") return to("glossary_node", false);
  return <>{to("glossary_node", true)}{to("glossary_term", false)}</>;
}

function empties(part: CatalogPart, { kind }: Shown, writable: boolean, onNavigate: KnowledgePageProps["onNavigate"]): { emptyTitle: string; empty: ReactNode } {
  const text = EMPTY[kind];
  return {
    emptyTitle: `No ${WORDS[kind].many} yet`,
    empty: writable
      ? <><p>{text}</p><div className="mt-3 flex flex-wrap gap-2"><NewButtons kind={kind} glossary={part === "glossary"} onNavigate={onNavigate} first /></div></>
      : <><p>{text}</p><p>Only people who can edit the catalog can add {WORDS[kind].many}.</p></>,
  };
}

const lineOf = (r: DefinitionRow, { kind }: Shown) => {
  const uses = usesOf(r);
  const nothing = r.kind === "glossary_node" ? "empty" : WORDS[kind].tables ? "no tables" : "not used";
  const on = r.kind === "glossary_node" || WORDS[kind].tables ? uses : `used in ${uses}`;
  return [short(meaningOf(r), LINE), uses === NOT_USED ? nothing : on, ...(r.path.length ? [short(r.path[r.path.length - 1]!, 40)] : [])];
};

const TERMS_OR_GROUPS = [{ value: "terms", label: "Terms", text: "Terms" }, { value: "groups", label: "Groups", text: "Groups" }];

/** What only the glossary has: groups beside its terms, and a new one of each. */
function ofGlossary(groups: boolean, writable: boolean, onNavigate: KnowledgePageProps["onNavigate"]) {
  return {
    within: "bar" as const,
    searchLabel: "Search terms and meanings",
    parts: <SegmentedControl label="Show" value={groups ? "groups" : "terms"} onChange={(v) => onNavigate(glossaryPath(v === "groups"))} options={TERMS_OR_GROUPS} />,
    more: writable ? [[{ id: "group", label: "New group", icon: Plus, onSelect: () => onNavigate(newPath("glossary_node")) }]] : undefined,
  };
}

function List({ part, currentPath, onNavigate }: KnowledgePageProps & { part: CatalogPart }) {
  const [state, onState] = useListAddress(currentPath, onNavigate);
  const glossary = part === "glossary";
  const groups = glossary && showsGroups(currentPath);
  const shown = shownIn(part, state, groups);
  const list = useDefinitionList(shown.kinds, state);
  const views = useListViews(`catalog-${shown.kind}`, []);
  const writable = list.query.data?.writable ?? false;
  const actions = useDefinitionActions();
  const menu = useDefinitionMenu(writable, actions, (about) => onNavigate(`${thingPath(about.reference, state)}&edit=1`));

  const rowOf = (row: DefinitionRow): ListRow => {
    const path = thingPath(row.reference, state);
    const Icon = WORDS[row.kind].icon;
    return {
      id: row.reference,
      name: row.name,
      href: inBase(path),
      onOpen: () => onNavigate(path),
      mark: <Icon aria-hidden className="size-4 shrink-0 text-muted-foreground" />,
      line: lineOf(row, shown),
      ...menu(row),
    };
  };

  return (
    <CatalogFrame part={part} onNavigate={onNavigate}>
      <ListPage
        {...list}
        title={groups ? "Groups" : partLabel(part)}
        holds={`The ${shown.many}`}
        nouns={[shown.one, shown.many]}
        nameLabel={shown.One}
        icon={WORDS[shown.kind].icon}
        ranked={false}
        state={state}
        onState={onState}
        startSort={{ key: "name", dir: "asc" }}
        columns={columnsOf(shown)}
        rowOf={rowOf}
        wraps
        views={views}
        filters={filtersOf(shown, list.choices)}
        action={(writable || !list.query.data) && list.all !== 0 && <NewButtons className={soon(list.query.data)} kind={shown.kind} glossary={glossary} onNavigate={onNavigate} />}
        {...(glossary ? ofGlossary(groups, writable, onNavigate) : { within: "tab" as const, searchLabel: `Search ${shown.many}` })}
        {...empties(part, shown, writable, onNavigate)}
      />
      {actions.dialogs}
    </CatalogFrame>
  );
}

/** The terms, tags, domains or data products of the catalog, or a new one being written (#3344, #3346 to #3348). */
export function DefinitionsPage({ part, ...props }: KnowledgePageProps & { part: CatalogPart }) {
  const writes = newIn(props.currentPath);
  if (writes) return <NewDefinition key={writes.kind} {...writes} {...props} />;
  return <List part={part} {...props} />;
}

export const GlossaryPage = (props: KnowledgePageProps) => <DefinitionsPage part="glossary" {...props} />;
export const TagsPage = (props: KnowledgePageProps) => <DefinitionsPage part="tags" {...props} />;
export const DomainsPage = (props: KnowledgePageProps) => <DefinitionsPage part="domains" {...props} />;
export const DataProductsPage = (props: KnowledgePageProps) => <DefinitionsPage part="data-products" {...props} />;
