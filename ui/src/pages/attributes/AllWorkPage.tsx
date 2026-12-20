import { useState } from "react";
import { useAttributeGroups, useAttributeWork, type AttributeDefinition, type AttributeGroup, type AttributeKind, type AttributeReason, type AttributeWork, type AttributeWorkItem } from "@/api/portal/hooks/attributes";
import { ManagersLock, PersonText } from "@/components/attributes/AttributeValues";
import { attributeRef, formatDay, KINDS, refusalText, VALUE_ID } from "@/components/attributes/attributeFormat";
import { findAttribute, formatTerm } from "@/components/attributes/attributeTerms";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { useIsMobile } from "@/hooks/useIsMobile";
import { inApp } from "@/lib/inApp";
import { SectionHeader } from "@/pages/projects/SectionTable";

// AllWorkPage is everything the reader can open that has one value of an
// attribute (#3156, #3157): the items holding it and everything linked to the
// projects holding it, by kind, each with why it is here. The address names
// the value by its text, or by an id for one that must not be in an address.

const PATTERN = /^\/attributes\/([^/]+)\/([^/]+)\/([^/]+)$/;

/** readSegment is one part of the address; one that was typed and does not decode is read as it is. */
function readSegment(s: string): string {
  try {
    return decodeURIComponent(s);
  } catch {
    return s;
  }
}

/** The kinds that share a section, as the project Overview shows them. */
const SHARED: Partial<Record<AttributeKind, AttributeKind>> = { collection: "asset" };

interface Section {
  kind: AttributeKind;
  title: string;
  items: AttributeWorkItem[];
}

/** sectionsOf is the work by kind in the server's order, collections beside assets. */
export function sectionsOf(work: AttributeWork, only: AttributeKind | ""): Section[] {
  const out = new Map<AttributeKind, Section>();
  for (const kind of kindsWith(work)) {
    if (only && kind !== only) continue;
    const under = sharedBy(kind, only);
    const s = out.get(under.kind) ?? { ...under, items: [] };
    s.items.push(...work.items[kind]!);
    out.set(under.kind, s);
  }
  return [...out.values()];
}

/** kindsWith is the kinds there is work of, in the server's order. */
const kindsWith = (work: AttributeWork): AttributeKind[] => work.kinds.filter((k) => (work.items[k] ?? []).length > 0);

/** sharedBy is the section a kind is in, its own when it is the one chosen. */
function sharedBy(kind: AttributeKind, only: AttributeKind | ""): Pick<Section, "kind" | "title"> {
  if (only) return { kind, title: KINDS[kind].many };
  const under = SHARED[kind] ?? kind;
  return { kind: under, title: under === "asset" ? "Assets and collections" : KINDS[under].many };
}

/** inSentence is an attribute's label inside a sentence: "billing code", but "PO number". */
export function inSentence(label: string): string {
  return /^[A-Z][a-z]/.test(label) ? label[0]!.toLowerCase() + label.slice(1) : label;
}

/** readAddress is the filter an address names, and its value as text when the address has it. */
function readAddress(route: string): { ref: string; term: string; typed: string } {
  const [group = "", attribute = "", value = ""] = (PATTERN.exec(route) ?? []).slice(1).map(readSegment);
  const ref = attributeRef(group, attribute);
  const byID = VALUE_ID.test(value);
  return { ref, term: formatTerm({ attribute: ref, op: byID ? "id" : "is", value }), typed: byID ? "" : value };
}

/** useNamedValue reads the value the address names, and the attribute and group it is of. */
function useNamedValue(route: string, sub: boolean) {
  const { ref, term, typed } = readAddress(route);
  const work = useAttributeWork([term], sub);
  const found = findAttribute(useAttributeGroups(undefined).data ?? [], ref);
  const looked = work.data?.filters[0];
  return {
    work,
    ...found,
    label: (found?.attribute ?? looked)?.label ?? "value",
    text: looked?.text ?? typed,
  };
}

export function AllWorkPage({ route, onNavigate }: { route: string; onNavigate: (path: string) => void }) {
  const [sub, setSub] = useState(true);
  const [kind, setKind] = useState<AttributeKind | "">("");
  const { work, group, attribute, label, text } = useNamedValue(route, sub);
  const { data, error, isLoading } = work;

  if (error) {
    return (
      <Alert variant="destructive">
        <AlertTitle>This page can&apos;t be shown</AlertTitle>
        <AlertDescription>{refusalText(error, "Try again.")}</AlertDescription>
      </Alert>
    );
  }
  const sections = data ? sectionsOf(data, kind) : [];
  const kinds = data ? kindsWith(data) : [];
  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div className="min-w-0 space-y-1.5">
          <Crumb group={group} label={label} managers={attribute?.visibility === "managers"} />
          <h1 className="text-2xl font-semibold tracking-tight [overflow-wrap:anywhere]">
            <Heading attribute={attribute} text={text} label={label} />
          </h1>
          <p className="text-sm text-muted-foreground">All work with this {inSentence(label)} that you can open.</p>
        </div>
        <div className="flex flex-wrap items-center gap-3 text-sm">
          <label className="flex items-center gap-2">
            <input type="checkbox" checked={sub} onChange={(e) => setSub(e.target.checked)} />
            Include sub-projects
          </label>
          <select aria-label="Kind" className="h-9 rounded-md border bg-background px-2 text-sm" value={kind} onChange={(e) => setKind(e.target.value as AttributeKind | "")}>
            <option value="">Kind: Any</option>
            {kinds.map((k) => (
              <option key={k} value={k}>
                {KINDS[k].many}
              </option>
            ))}
          </select>
        </div>
      </div>
      {isLoading && <p className="text-sm text-muted-foreground">Loading…</p>}
      {data && sections.length === 0 && <p className="rounded-xl border bg-card p-5 text-sm text-muted-foreground">No work you can open has this {inSentence(label)}.</p>}
      {sections.map((s) => (
        <WorkSection key={s.kind} section={s} onNavigate={onNavigate} />
      ))}
    </div>
  );
}

function Crumb({ group, label, managers }: { group: AttributeGroup | undefined; label: string; managers: boolean }) {
  return (
    <p className="text-sm text-muted-foreground">
      {group && `${group.label} › `}
      {label}
      {managers && <ManagersLock />}
    </p>
  );
}

/** Heading is the value. One nothing here holds has no text to show, and the attribute names the page. */
function Heading({ attribute, text, label }: { attribute: AttributeDefinition | undefined; text: string; label: string }) {
  if (!text) return <>{label}</>;
  if (attribute?.type === "person") return <PersonText email={text} />;
  return <>{attribute?.type === "date" ? formatDay(text) : text}</>;
}

function WorkSection({ section, onNavigate }: { section: Section; onNavigate: (path: string) => void }) {
  const [collapsed, setCollapsed] = useState(false);
  const phone = useIsMobile();
  const id = `all-work-${section.kind}`;
  return (
    <section aria-labelledby={id} className="overflow-hidden rounded-xl border bg-card">
      <SectionHeader id={id} kind={section.kind} title={section.title} count={section.items.length} icon={KINDS[section.kind].icon} collapsed={collapsed} onToggle={() => setCollapsed(!collapsed)} onNavigate={onNavigate} />
      {!collapsed && <div id={`${id}-body`}>{phone ? <WorkCards items={section.items} onNavigate={onNavigate} /> : <WorkTable items={section.items} onNavigate={onNavigate} />}</div>}
    </section>
  );
}

interface ItemsProps {
  items: AttributeWorkItem[];
  onNavigate: (path: string) => void;
}

const rowKey = (it: AttributeWorkItem) => `${it.kind}:${it.id}`;

function WorkTable({ items, onNavigate }: ItemsProps) {
  return (
    <Table className="table-fixed">
      <TableHeader>
        <TableRow>
          <TableHead>Name</TableHead>
          <TableHead className="w-[44%]">Why it is here</TableHead>
          <TableHead className="w-[20%]">Owner</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {items.map((it) => (
          <TableRow key={rowKey(it)}>
            <TableCell className="whitespace-normal [overflow-wrap:anywhere]">
              <ItemName item={it} onNavigate={onNavigate} />
            </TableCell>
            <TableCell className="whitespace-normal">
              <Why item={it} onNavigate={onNavigate} />
            </TableCell>
            <TableCell className="whitespace-normal text-muted-foreground [overflow-wrap:anywhere]">
              <Owner item={it} />
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

function WorkCards({ items, onNavigate }: ItemsProps) {
  return (
    <ul className="divide-y">
      {items.map((it) => (
        <li key={rowKey(it)} className="space-y-1 px-4 py-3 text-sm">
          <ItemName item={it} onNavigate={onNavigate} />
          <div>
            <Why item={it} onNavigate={onNavigate} />
          </div>
        </li>
      ))}
    </ul>
  );
}

function Owner({ item }: { item: AttributeWorkItem }) {
  const owner = item.facts.owner;
  return typeof owner === "string" && owner ? <PersonText email={owner} /> : <>—</>;
}

function ItemName({ item, onNavigate }: { item: AttributeWorkItem; onNavigate: (path: string) => void }) {
  if (!item.path) return <span className="font-medium">{item.name}</span>;
  return (
    <button type="button" className="text-left font-medium text-primary hover:underline" onClick={() => onNavigate(inApp(item.path))}>
      {item.name}
    </button>
  );
}

/** Why says how an item is here: it holds the value, it is there through a project that does, or both. */
function Why({ item, onNavigate }: { item: AttributeWorkItem; onNavigate: (path: string) => void }) {
  const held = item.reasons.some((r) => !r.project);
  const through = item.reasons.filter((r): r is AttributeReason & { project: string } => !!r.project);
  return (
    <span className="inline-flex flex-wrap items-center gap-1.5">
      {held && <Badge variant="info">Has the value</Badge>}
      {through.map((r) => (
        <span key={r.project}>
          {item.kind === "project" ? "Sub-project of" : "Through"}{" "}
          <button type="button" className="text-primary hover:underline" onClick={() => onNavigate(`/projects/${encodeURIComponent(r.project)}`)}>
            {r.project_name}
          </button>
        </span>
      ))}
    </span>
  );
}
