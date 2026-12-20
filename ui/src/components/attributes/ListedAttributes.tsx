import { createContext, useContext, useMemo, type ReactNode } from "react";
import {
  useAttributeValues,
  useFilterGroups,
  type AttributeGroup,
  type AttributeGroupView,
  type AttributeKind,
  type AttributeReason,
  type AttributeType,
  type AttributeView,
} from "@/api/portal/hooks/attributes";
import { TableCell, TableHead } from "@/components/ui/table";
import { cn } from "@/lib/utils";
import { AttributeValues } from "./AttributeValues";
import { attributeRef, shownValue, workPath } from "./attributeFormat";
import { parseTerm } from "./attributeTerms";

// The attributes a list shows (#3156, #3157): one column for each attribute
// marked Show in lists that something listed holds, and for each one the list
// is filtered by. Every kind's list draws them with these parts.

export interface AttributeColumn {
  /** The group and attribute keys, with a dot between. */
  ref: string;
  group: string;
  label: string;
  type: AttributeType;
  multiple?: boolean;
  visibility: AttributeView["visibility"];
  key: string;
}

type Values = Record<string, AttributeGroupView[]>;

/** valueOf is what an item holds for a column's attribute. */
export function valueOf(groups: AttributeGroupView[] | undefined, ref: string): AttributeView | undefined {
  for (const g of groups ?? []) for (const a of g.attributes) if (attributeRef(g.key, a.key) === ref) return a;
  return undefined;
}

/** columnsOf is the columns a list shows, in the order the groups define them. */
export function columnsOf(groups: AttributeGroup[], values: Values, filtered: string[]): AttributeColumn[] {
  const held = new Set<string>();
  for (const item of Object.values(values)) {
    for (const g of item) for (const a of g.attributes) if (a.values.length > 0) held.add(attributeRef(g.key, a.key));
  }
  return groups.flatMap((g) =>
    g.attributes
      .map((a) => ({ ref: attributeRef(g.key, a.key), group: g.key, key: a.key, label: a.label, type: a.type, multiple: a.multiple, visibility: a.visibility, listed: a.show_in_lists }))
      .filter((c) => filtered.includes(c.ref) || (c.listed && held.has(c.ref)))
      .map(({ listed: _listed, ...c }) => c),
  );
}

interface Listed {
  columns: AttributeColumn[];
  values: Values;
  /** Why each item matches the filters, when the list is filtered. */
  reasons: Record<string, AttributeReason[]>;
  /** The filters of the list, to open all work with a value held through a project. */
  terms: string[];
  onNavigate: (path: string) => void;
}

const NONE: Listed = { columns: [], values: {}, reasons: {}, terms: [], onNavigate: () => undefined };
const ListedContext = createContext<Listed>(NONE);

const NO_IDS: string[] = [];
const NO_GROUPS: AttributeGroup[] = [];
const NO_VALUES: Values = {};

/** useHeld is the groups a kind is filtered by and what the items listed hold of them. */
function useHeld(kind: AttributeKind, ids: string[]): { groups: AttributeGroup[]; values: Values } {
  const groups = useFilterGroups(kind).data ?? NO_GROUPS;
  // With no attribute defined for the kind there is nothing to ask the rows for.
  const defined = groups.some((g) => g.kinds.includes(kind) && g.attributes.length > 0);
  return { groups, values: useAttributeValues(kind, defined ? ids : NO_IDS).data ?? NO_VALUES };
}

/** ListedAttributes gives the rows inside it the attributes their list shows. */
export function ListedAttributes({
  kind,
  ids,
  also,
  held,
  terms,
  reasons,
  onNavigate,
  children,
}: {
  kind: AttributeKind;
  ids: string[];
  /** Items of a second kind in the same list: a folder's folders beside its files. */
  also?: { kind: AttributeKind; ids: string[] };
  /** What each item holds, for a list whose own answer carries it. */
  held?: Values;
  terms?: string[];
  reasons?: Record<string, AttributeReason[]>;
  onNavigate: (path: string) => void;
  children: ReactNode;
}) {
  const own = useHeld(kind, held ? NO_IDS : ids);
  const second = useHeld(also?.kind ?? kind, also?.ids ?? NO_IDS);
  const listed = useMemo<Listed>(() => {
    const values = { ...(held ?? own.values), ...second.values };
    const of = terms ?? [];
    const filtered = of.map((t) => parseTerm(t).attribute);
    const columns = [...columnsOf(own.groups, values, filtered), ...columnsOf(second.groups, values, filtered)];
    return { columns: columns.filter((c, i) => columns.findIndex((o) => o.ref === c.ref) === i), values, reasons: reasons ?? {}, terms: of, onNavigate };
  }, [own.groups, own.values, second.groups, second.values, held, terms, reasons, onNavigate]);
  return <ListedContext.Provider value={listed}>{children}</ListedContext.Provider>;
}

export const useListedColumns = () => useContext(ListedContext).columns;
export const useListedValues = () => useContext(ListedContext).values;

/** The width of an attribute's column in a table whose widths are fixed. */
export const COLUMN_WIDTH = 130;

/** useWidthWith is the least width a fixed table needs for its own columns and the attributes beside them; past it the table scrolls in its card. */
export function useWidthWith(own: number): { minWidth: number } | undefined {
  const { length } = useListedColumns();
  return length > 0 ? { minWidth: own + length * COLUMN_WIDTH } : undefined;
}

/** AttributeHeads is the columns' headings, in a table's heading row. */
export function AttributeHeads({ fixed, className }: { /** In a table whose widths are fixed. */ fixed?: boolean; className?: string }) {
  return (
    <>
      {useListedColumns().map((c) => (
        <TableHead key={c.ref} className={cn("text-muted-foreground", className)} style={fixed ? { width: COLUMN_WIDTH } : undefined}>
          {c.label}
        </TableHead>
      ))}
    </>
  );
}

/** AttributeCells is one row's values, in the columns' order. */
export function AttributeCells({ id, className }: { id: string; className?: string }) {
  return (
    <>
      {useListedColumns().map((c) => (
        <TableCell key={c.ref} className={cn("whitespace-normal", className)}>
          <ListedValue id={id} column={c} />
        </TableCell>
      ))}
    </>
  );
}

/** ListedValue is what a row holds for a column, or what it has through its project when that is why it is listed. */
export function ListedValue({ id, column: c }: { id: string; column: AttributeColumn }) {
  const { values, reasons, terms, onNavigate } = useContext(ListedContext);
  const view = valueOf(values[id], c.ref);
  if (view && view.values.length > 0) return <AttributeValues group={c.group} view={view} onNavigate={onNavigate} line />;
  const through = (reasons[id] ?? []).find((r) => r.attribute === c.ref && r.project);
  if (!through) return null;
  const term = terms.map(parseTerm).find((t) => t.attribute === c.ref);
  const path = workPath(c.group, c, { id: term?.op === "id" ? term.value : undefined, text: through.text });
  return (
    <>
      {through.text &&
        (path ? (
          <button
            type="button"
            className="text-left text-primary hover:underline"
            onClick={(e) => {
              e.stopPropagation();
              onNavigate(path);
            }}
          >
            {through.text}
          </button>
        ) : (
          through.text
        ))}
      <div className="text-xs text-muted-foreground">Through {through.project_name}</div>
    </>
  );
}

/** AttributeText is a row's values as words, inside a card or row that is one button, where a value cannot be a link of its own. */
export function AttributeText({ id, className }: { id: string; className?: string }) {
  const { columns, values } = useContext(ListedContext);
  const said = columns.flatMap((c) => {
    const held = valueOf(values[id], c.ref)?.values ?? [];
    return held.length > 0 ? [`${c.label} ${held.map((v) => shownValue(c.type, v)).join(", ")}`] : [];
  });
  if (said.length === 0) return null;
  return <span className={cn("block truncate text-xs text-muted-foreground", className)}>{said.join(" · ")}</span>;
}

/** PlainValue is what a row holds for a column as words, in a list whose clicks select its rows. */
export function PlainValue({ id, column: c }: { id: string; column: AttributeColumn }) {
  const view = valueOf(useListedValues()[id], c.ref);
  return view ? <AttributeValues group={c.group} view={view} line /> : null;
}

/** AttributeLine is a row's values on lines of their own, where a list has no columns: a card, a tile, a phone. */
export function AttributeLine({ id, className }: { id: string; className?: string }) {
  const { columns, values, reasons } = useContext(ListedContext);
  const held = columns.filter((c) => (valueOf(values[id], c.ref)?.values.length ?? 0) > 0 || (reasons[id] ?? []).some((r) => r.attribute === c.ref && r.project));
  if (held.length === 0) return null;
  return (
    <dl data-testid="attribute-line" className={cn("mt-1 grid grid-cols-[minmax(0,2fr)_minmax(0,3fr)] gap-x-3 gap-y-0.5 text-xs", className)}>
      {held.map((c) => (
        <div key={c.ref} className="contents">
          <dt className="truncate text-muted-foreground">{c.label}</dt>
          <dd className="min-w-0">
            <ListedValue id={id} column={c} />
          </dd>
        </div>
      ))}
    </dl>
  );
}
