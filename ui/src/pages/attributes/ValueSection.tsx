import { useId, useState } from "react";
import { ArrowDown, ArrowUp, Check, ChevronDown, ChevronRight, FolderKanban } from "lucide-react";

import type { AttributeReason } from "@/api/portal/hooks/attributes";
import { useValueWorkOf, type FoundItem, type WorkAsked, type WorkKind, type WorkSort } from "@/api/portal/hooks/attributeWork";
import { Marked } from "@/components/patterns/Marked";
import { Person } from "@/components/patterns/Person";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { When } from "@/components/ui/values";
import { inApp } from "@/lib/inApp";
import { sayCount } from "@/lib/values";
import { cn } from "@/lib/utils";
import { LinkTo } from "@/pages/projects/parts";
import { toProject, type Navigate } from "@/pages/projects/words";
import { kindWords } from "./valueAddress";

interface RowProps {
  kind: WorkKind;
  asked: WorkAsked;
  noun: string;
  onNavigate: Navigate;
}

interface SectionProps extends RowProps {
  /** The first few, which came with the page. */
  items: FoundItem[];
  count: number;
  phone: boolean;
  open: boolean;
  /** Its table says what the columns are, and sorts by them. */
  heads: boolean;
  onOpen: (open: boolean) => void;
  onSort: (sort: WorkSort) => void;
}

/** What there is of one kind. */
export function ValueSection({ items, count, phone, open, heads, onOpen, onSort, ...row }: SectionProps) {
  const id = useId();
  const [more, setMore] = useState(false);
  const rest = useValueWorkOf(row.kind, row.asked, more && count > items.length);
  const { icon: Icon, many } = kindWords(row.kind);
  const Arrow = open ? ChevronDown : ChevronRight;
  const shown = rest.data?.pages.flatMap((p) => p.items) ?? items;
  return (
    <Card role="region" aria-labelledby={id} className="gap-1 px-3.5 py-2">
      <h2 id={id} className="font-semibold">
        <Button type="button" variant="ghost" className="-ml-1.5 px-1.5 font-semibold" aria-expanded={open} onClick={() => onOpen(!open)}><Arrow aria-hidden /><Icon aria-hidden className="text-muted-foreground" />{many} <span className="font-normal text-muted-foreground">{sayCount(count)}</span></Button>
      </h2>
      {open && (
        <>
          {phone ? <ul>{shown.map((i) => <Line key={i.id} item={i} {...row} />)}</ul> : <Rows items={shown} heads={heads} many={many} onSort={onSort} {...row} />}
          <TheRest rest={rest} left={count - shown.length} onMore={() => (more ? void rest.fetchNextPage() : setMore(true))} />
        </>
      )}
    </Card>
  );
}

function TheRest({ rest, left, onMore }: { rest: ReturnType<typeof useValueWorkOf>; left: number; onMore: () => void }) {
  if (rest.isError) return <p role="alert" className="text-destructive">More items could not be loaded. <Button type="button" variant="link" size="text" onClick={() => void rest.refetch()}>Try again</Button></p>;
  return left > 0 && <Button type="button" variant="link" className="-ml-1 w-fit px-1" busy={rest.isFetching && "Loading…"} onClick={onMore}>Show more ({sayCount(left)} remaining)</Button>;
}

const text = (v: unknown) => (typeof v === "string" ? v : "");
const ownerOf = (i: FoundItem) => text(i.facts.owner) || text(i.facts.updated_by);

function Name({ item, asked, onNavigate }: { item: FoundItem } & Pick<RowProps, "asked" | "onNavigate">) {
  const name = <span className="line-clamp-3 wrap-anywhere"><Marked text={item.name || "No name"} find={asked.q} /></span>;
  return inApp(item.path) ? <LinkTo to={inApp(item.path)} onNavigate={onNavigate} className="font-medium">{name}</LinkTo> : <span className="font-medium">{name}</span>;
}

const Owner = ({ item }: { item: FoundItem }) => (ownerOf(item) ? <Person email={ownerOf(item)} /> : <span className="text-muted-foreground">No owner</span>);
const Changed = ({ item }: { item: FoundItem }) => (text(item.facts.updated_at) ? <When at={text(item.facts.updated_at)} /> : null);

const HEADS: [string, WorkSort | "", string][] = [["Name", "name", ""], ["Reason", "", "w-[34%]"], ["Owner", "owner", "w-[19%]"], ["Last changed", "changed", "w-[14%]"]];

function Rows({ items, heads, many, onSort, ...row }: RowProps & { items: FoundItem[]; heads: boolean; many: string; onSort: (sort: WorkSort) => void }) {
  return (
    <Table aria-label={many} className="table-fixed">
      <TableHeader>
        <TableRow className={heads ? "" : "border-0"}>{HEADS.map(([label, by, width]) => <Head key={label} label={label} by={by} width={width} sort={row.asked.sort} onSort={heads ? onSort : undefined} />)}</TableRow>
      </TableHeader>
      <TableBody>
        {items.map((i) => (
          <TableRow key={i.id}>
            <TableCell className="align-top whitespace-normal"><Name item={i} {...row} /></TableCell>
            <TableCell className="w-[34%] align-top whitespace-normal"><Why item={i} {...row} /></TableCell>
            <TableCell className="w-[19%] align-top"><Owner item={i} /></TableCell>
            <TableCell className="w-[14%] align-top text-muted-foreground"><Changed item={i} /></TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

function Head({ label, by, width, sort, onSort }: { label: string; by: WorkSort | ""; width: string; sort: WorkSort; onSort?: (sort: WorkSort) => void }) {
  // Without its words the row still gives the columns their widths.
  if (!onSort) return <TableHead className={cn("h-0 p-0", width)}><span className="sr-only">{label}</span></TableHead>;
  if (!by) return <TableHead className={width}>{label}</TableHead>;
  const on = sort.replace("-", "") === by;
  const down = sort.startsWith("-");
  const Arrow = down ? ArrowDown : ArrowUp;
  // Dates start with the newest, names with the first letter.
  const first = by === "changed" ? "-changed" : by;
  const other = (down ? by : `-${by}`) as WorkSort;
  return (
    <TableHead className={width} aria-sort={on ? (down ? "descending" : "ascending") : "none"}>
      <Button type="button" variant="ghost" className="-ml-2 px-2" onClick={() => onSort(on ? other : first)}>{label}{on && <Arrow aria-hidden />}</Button>
    </TableHead>
  );
}

function Line({ item, ...row }: RowProps & { item: FoundItem }) {
  return (
    <li className="border-t py-2 first:border-t-0">
      <Name item={item} {...row} />
      <Why item={item} {...row} />
      <div className="mt-1 flex flex-wrap items-center justify-between gap-x-3 text-xs text-muted-foreground"><Owner item={item} /><Changed item={item} /></div>
    </li>
  );
}

const FEW = 2;

/** Why it is in the list: it has the value, or a project it is in does. */
function Why({ item: { kind, reasons = [] }, asked, onNavigate }: RowProps & { item: FoundItem }) {
  const [all, setAll] = useState(false);
  const fits = (r: AttributeReason) => Number(Boolean(asked.q) && (r.project_name ?? "").toLowerCase().includes(asked.q.toLowerCase()));
  const sorted = [...reasons].sort((a, b) => fits(b) - fits(a));
  const shown = all ? sorted : sorted.slice(0, FEW);
  return (
    <div className="grid justify-items-start md:-mt-0.5 text-xs text-muted-foreground">
      {shown.map((r) => r.project
        ? <span key={r.project} className="flex max-w-full min-w-0 items-center gap-1"><FolderKanban aria-hidden className="size-3.25 shrink-0" /><span className="shrink-0">{kind === "project" ? "Sub-project of" : "In"}</span><LinkTo to={toProject(r.project)} onNavigate={onNavigate} className="min-h-6 min-w-0 text-link"><span className="line-clamp-2 wrap-anywhere"><Marked text={r.project_name || "a project"} find={asked.q} /></span></LinkTo></span>
        : <span key="own" className="flex min-h-6 items-center gap-1"><Check aria-hidden className="size-3.25 shrink-0" />Set directly on this item</span>)}
      {sorted.length > FEW && <Button type="button" variant="link" className="-ml-1 px-1 text-xs md:h-6" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show less" : `and ${sorted.length - FEW} more`}</Button>}
    </div>
  );
}
