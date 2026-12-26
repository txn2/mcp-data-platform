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
import { useListAddress } from "@/lib/useListAddress";
import { CatalogFrame } from "../parts/CatalogFrame";
import { CATALOG_PARTS, partLabel, thingPath, type CatalogPart } from "../parts/catalogPlaces";
import type { KnowledgePageProps } from "../parts/KnowledgeFrame";
import { short } from "../insights/words";
import { glossaryPath, newIn, newPath, showsGroups } from "./address";
import { NewDefinition } from "./DefinitionWriting";
import { useDefinitionActions, useDefinitionMenu } from "./useDefinitionActions";
import { sayInside, sayPlaces, WORDS } from "./words";

const NOTHING = "Nothing written yet";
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
const usesOf = (r: DefinitionRow) => (r.kind === "glossary_node" ? sayInside(r.children) : sayPlaces(r)) || "Nothing";
const pathOf = (r: DefinitionRow) => r.path.join(" › ") || "None";
const quiet = (text: string, nothing: string) => (text === nothing ? <Gap kind="none">{text}</Gap> : <bdi>{text}</bdi>);

function columnsOf({ kind, kinds }: Shown): ListColumn<DefinitionRow>[] {
  const group = kind === "glossary_node";
  const uses = { cell: (r: DefinitionRow) => quiet(usesOf(r), "Nothing"), text: usesOf, width: 180, order: "amount" as const };
  const heading = kinds.length > 1 ? "It is on, or holds" : WORDS[kind].tables ? "It has" : "It is on";
  return [
    { id: "meaning", label: "What it means", text: meaningOf, cell: (r) => quiet(meaningOf(r), NOTHING), width: 300 },
    ...(group || kind === "glossary_term" ? [{ id: "group", label: group ? "Inside" : "Group", text: pathOf, cell: (r: DefinitionRow) => quiet(pathOf(r), "None"), width: 160 }] : []),
    group ? { id: "children", label: "It has", ...uses } : { id: "used", label: heading, ...uses },
    { id: "changed", label: "Changed", text: (r) => r.changed_at, cell: (r) => (r.changed_at ? <When at={r.changed_at} /> : <Gap kind="none">Never</Gap>), width: 110, order: "time" },
  ];
}

type Choices = ReturnType<typeof useDefinitionList>["choices"];
const MEANINGS: Record<string, string> = { written: "Written", nothing: NOTHING };

function filtersOf({ kind }: Shown, choices: Choices): ListFilter[] {
  const tables = WORDS[kind].tables;
  const used: Record<string, string> = tables ? { yes: "Has tables", no: "Has no tables" } : { yes: "On a table or column", no: "Not used" };
  return [
    ...(kind === "glossary_term" ? [{ id: "group", label: "Group", options: choices("group", (v) => (v === "" ? "In no group" : undefined)) }] : []),
    { id: "meaning", label: "Meaning", options: choices("meaning", (v) => MEANINGS[v]) },
    ...(kind === "glossary_node" ? [] : [{ id: "used", label: "In use", options: choices("used", (v) => used[v]) }]),
    { id: "changed_by", label: "Changed by", options: choices("changed_by", (v) => (v === "" ? "Nobody yet" : undefined)) },
    { id: "changed", label: "Changed", kind: "days" as const, options: [] },
  ];
}

const EMPTY: Partial<Record<DefinitionKind, string>> = {
  glossary_term: "Write down what a word means here, such as “Net sales: sales minus returns and discounts, before tax”. Assistants use it when someone asks about it.",
  glossary_node: "A group holds words of one subject, such as Finance.",
};

function NewButtons({ kind, glossary, onNavigate, first }: { kind: DefinitionKind; glossary: boolean; onNavigate: KnowledgePageProps["onNavigate"]; /** Nothing is there yet, so only what this list holds is offered. */ first?: boolean }) {
  const to = (k: DefinitionKind, plain: boolean) => <Button type="button" variant={plain ? "outline" : "default"} onClick={() => onNavigate(newPath(k))}><Plus aria-hidden />New {WORDS[k].one}</Button>;
  if (!glossary) return to(kind, false);
  if (first && kind === "glossary_node") return to("glossary_node", false);
  return <>{to("glossary_node", true)}{to("glossary_term", false)}</>;
}

function empties(part: CatalogPart, { kind }: Shown, writable: boolean, onNavigate: KnowledgePageProps["onNavigate"]): { emptyTitle: string; empty: ReactNode } {
  const text = EMPTY[kind] ?? CATALOG_PARTS.find((p) => p.id === part)!.about;
  return {
    emptyTitle: `There are no ${WORDS[kind].many} yet`,
    empty: writable
      ? <><p>{text}</p><div className="mt-3 flex flex-wrap justify-center gap-2"><NewButtons kind={kind} glossary={part === "glossary"} onNavigate={onNavigate} first /></div></>
      : <><p>{text}</p><p>Someone who writes in the catalog can add the first one.</p></>,
  };
}

const lineOf = (r: DefinitionRow, { kind }: Shown) => {
  const uses = usesOf(r);
  const nothing = r.kind === "glossary_node" ? "nothing in it" : WORDS[kind].tables ? "no tables" : "not used";
  const on = r.kind === "glossary_node" || WORDS[kind].tables ? uses : `on ${uses}`;
  return [short(meaningOf(r), LINE), uses === "Nothing" ? nothing : on, ...(r.path.length ? [short(r.path[r.path.length - 1]!, 40)] : [])];
};

function List({ part, currentPath, onNavigate }: KnowledgePageProps & { part: CatalogPart }) {
  const [state, onState] = useListAddress(currentPath, onNavigate);
  const groups = part === "glossary" && showsGroups(currentPath);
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
        within="tab"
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
        searchLabel={part === "glossary" ? "Search words and meanings" : `Search ${shown.many} and their meanings`}
        parts={part === "glossary" && <SegmentedControl label="Show" value={groups ? "groups" : "terms"} onChange={(v) => onNavigate(glossaryPath(v === "groups"))} options={[{ value: "terms", label: "A to Z", text: "A to Z" }, { value: "groups", label: "Groups", text: "Groups" }]} />}
        action={writable && list.all !== 0 && <NewButtons kind={shown.kind} glossary={part === "glossary"} onNavigate={onNavigate} />}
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
