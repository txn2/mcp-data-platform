import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { CircleCheck, Eye } from "lucide-react";

import { listQuery, type FilterValue, type ServerList } from "@/api/list";
import { apiFetch } from "@/api/portal/client";
import { ASSET_LISTS, type AssetRow } from "@/api/portal/hooks/assetList";
import { askTerms } from "@/components/attributes/termList";
import { Board, type BoardCard, type BoardColumn } from "@/components/ui/board";
import { LoadingRows, NotLoaded } from "@/components/ui/say";
import { Status } from "@/components/ui/status";
import { When } from "@/components/ui/values";
import type { ListState } from "@/lib/list";
import { sayCount } from "@/lib/values";
import type { NameOf } from "../list/columns";
import type { AssetDoing } from "../list/doing";
import { kindWord, Signs, STATUS, statusWord } from "../parts/words";

const MOST = 200;
const TAGS = 12;
const REST = "other tags";
const STATUSES = ["published", "draft", "deprecated", "none"] as const;

/** The columns of a board by tag: the most used ones, and one for the rest. */
export const tagColumns = (tags: FilterValue[]): string[] => [...tags].sort((a, b) => b.count - a.count).slice(0, TAGS).map((t) => t.value);

interface Cards {
  columns: { id: string; title: string; count?: number }[];
  /** The columns that an asset stands in. */
  inside: (asset: AssetRow) => string[];
}

export function cardsBy(by: "status" | "tag", filters: ServerList<AssetRow>["filters"]): Cards {
  const count = (filter: string, value: string) => filters[filter]?.find((f) => f.value === value)?.count;
  if (by === "status") {
    return { columns: STATUSES.map((s) => ({ id: s, title: STATUS[s].word, count: count("status", s) ?? 0 })), inside: (a) => [a.status?.value ?? "none"] };
  }
  const tags = tagColumns(filters.tag ?? []);
  const inside = (a: AssetRow) => {
    const known = a.tags.filter((t) => tags.includes(t)).map((t) => `tag:${t}`);
    return a.tags.length > known.length || a.tags.length === 0 ? [...known, REST] : known;
  };
  return { columns: [...tags.map((t) => ({ id: `tag:${t}`, title: t, count: count("tag", t) })), { id: REST, title: "Other or no tag" }], inside };
}

/** The cards of a board, asked with the question the list was asked. The old ones stay until the next are here. */
export function useBoard(by: "status" | "tag" | null, asked: ListState) {
  const { path, state } = askTerms("/assets/list", { ...asked, page: 1 });
  const url = `${path}${path.includes("?") ? "&" : "?"}${listQuery(state, MOST)}`;
  return useQuery({ queryKey: [...ASSET_LISTS, "board", url], queryFn: () => apiFetch<ServerList<AssetRow>>(url), placeholderData: keepPreviousData, enabled: by !== null });
}

interface Props {
  by: "status" | "tag";
  read: ReturnType<typeof useBoard>;
  name: string;
  nameOf: NameOf;
  onOpen: (id: string) => void;
  onLook: (id: string) => void;
  onDo: (what: AssetDoing["what"], items: AssetRow[]) => void;
}

/** The assets of a view in columns. One in several columns is the same asset. */
export function ViewBoard({ by, read, name, nameOf, onOpen, onLook, onDo }: Props) {
  if (read.isError) return <div className="rounded-lg border bg-card px-5"><NotLoaded what="The board" onRetry={() => void read.refetch()} /></div>;
  if (!read.data) return <div className="rounded-lg border bg-card px-3.5"><LoadingRows rows={8} /></div>;
  const { items, filters, total } = read.data;
  const { columns, inside } = cardsBy(by, filters);
  const cards: BoardCard[] = items.flatMap((a) => inside(a).map((column) => ({
    id: `${column}/${a.id}`,
    in: column,
    title: a.name,
    foot: <><span>{kindWord(a.kind_label)}</span><span>{a.mine ? "You" : nameOf(a.owner_email)}</span><When at={a.updated_at} />{by === "tag" && a.status && <Status word={statusWord(a.status.value)} />}<Signs asset={a} /></>,
    actions: [
      { id: "look", label: "Preview", icon: Eye, onSelect: () => onLook(a.id) },
      ...(a.may_change ? [{ id: "status", label: "Set status…", icon: CircleCheck, onSelect: () => onDo("status", [a]) }] : []),
    ],
  })));
  const drawn: BoardColumn[] = columns.map(({ count, ...c }) => {
    const here = cards.filter((card) => card.in === c.id).length;
    const more = Math.max(0, (count ?? here) - here);
    return { ...c, ...(more > 0 && { foot: <p className="px-1 text-xs text-muted-foreground">{sayCount(more)} more not shown</p> }) };
  });
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-2">
      {by === "tag" && <p className="text-muted-foreground">An asset with several tags appears in several columns.</p>}
      {total > items.length && <p className="text-muted-foreground">The board shows the first {sayCount(items.length)} of {sayCount(total)}. Search or filter to see the others.</p>}
      <Board label={`${name}, by ${by}`} columns={drawn} startAt={drawn.find((c) => cards.some((card) => card.in === c.id))?.id} cards={cards} onOpen={(id) => onOpen(id.slice(id.lastIndexOf("/") + 1))} />
    </div>
  );
}
