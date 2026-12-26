import { useState, type ReactNode } from "react";
import { FolderPlus, Pencil, Share2, Trash2 } from "lucide-react";

import { useStarCollection, type CollectionRow } from "@/api/portal/hooks/collectionList";
import type { Action } from "@/components/ui/action-menu";
import { Badge } from "@/components/ui/badge";
import type { ListColumn, ListRow, ListSelection } from "@/components/ui/list";
import type { FilterChoice, ListFilter } from "@/components/ui/list-filters";
import { When } from "@/components/ui/values";
import { inBase } from "@/lib/inApp";
import { toast } from "@/lib/toast";
import { useSelection } from "@/lib/useSelection";
import { plural, sayWhen } from "@/lib/values";
import { markdownToPlainText } from "@/lib/markdownText";
import { useAuthStore } from "@/stores/auth";
import { OwnerWords, TagChips, type NameOf } from "../list/columns";
import type { Partly } from "../list/partly";
import type { Navigate } from "../parts/AssetsFrame";
import { PartlyDone } from "../parts/PartlyDone";
import { whoOpens } from "../parts/words";
import { CollectionPicture } from "./CollectionPicture";
import { COLLECTIONS, CollectionWindow, mayGiveCollection, type CollectionDoing } from "./CollectionWindows";

const MOST = 500;

/** What the lists of collections say of each. */
export const collectionColumns = (nameOf: NameOf): ListColumn<CollectionRow>[] => [
  { id: "assets", label: "Assets", text: (c) => String(c.assets), width: 76, order: "amount", number: true },
  { id: "owner", label: "Owner", text: (c) => nameOf(c.owner_email), width: 140, order: "text" },
  { id: "updated", label: "Updated", text: (c) => sayWhen(new Date(c.updated_at)), cell: (c) => <When at={c.updated_at} />, width: 104, order: "time" },
  { id: "access", label: "Visible to", text: (c) => whoOpens(c, nameOf), width: 150 },
  { id: "tag", label: "Asset tags", text: (c) => c.tags.join(", ") || "None", cell: (c) => <TagChips tags={c.tags} />, width: 170 },
  { id: "purpose", label: "Description", text: (c) => markdownToPlainText(c.description).slice(0, 200) || "None", width: 220, hidden: true },
  { id: "project", label: "Project", text: (c) => c.projects.map((p) => p.name).join(", ") || "None", width: 150, hidden: true },
  { id: "created", label: "Created", text: (c) => (c.created_at ? sayWhen(new Date(c.created_at)) : "None"), cell: (c) => (c.created_at ? <When at={c.created_at} /> : null), width: 104, order: "time", hidden: true },
];

type Choices = (filter: string, name?: (value: string) => string | undefined) => FilterChoice[];

const OWNER_STATE: Record<string, string> = { left: "Owner has left", key: "Created with an API key", person: "A person" };

export function collectionFilters(choices: Choices, admin = false): ListFilter[] {
  const projects = choices("project");
  return [
    { id: "tag", label: "Asset tag", options: choices("tag") },
    { id: "owner", label: "Owner", options: choices("owner") },
    ...(projects.some((c) => c.value !== "none") ? [{ id: "project", label: "Project", options: projects }] : []),
    { id: "assets", label: "Empty", kind: "only", options: choices("assets") },
    { id: "starred", label: "Favorites", kind: "only", options: choices("starred") },
    { id: "updated", label: "Updated", kind: "days", options: choices("updated") },
    { id: "created", label: "Created", kind: "days", options: choices("created") },
    ...(admin ? [{ id: "owner_state", label: "Owner type", options: choices("owner_state", (v) => OWNER_STATE[v]) }] : []),
  ];
}

interface Options {
  list: { rows: CollectionRow[]; total: number; nameOf: NameOf };
  toCollection: (id: string) => string;
  /** The reader looks at everybody's collections. */
  admin?: boolean;
  /** What else an administrator can do with them. */
  more?: (items: CollectionRow[]) => Action[];
  onNavigate: Navigate;
}

/** How many of the chosen collections are not on the page that is shown. */
const awayFrom = (rows: CollectionRow[], chosen: CollectionRow[], doing: CollectionDoing) => (doing.items.length > 1 ? chosen.filter((c) => !rows.some((r) => r.id === c.id)).length : 0);

/** What is done with collections: what an administrator can do beside the rest, or else adding them to a project. */
type Doer = (what: CollectionDoing["what"], label: string, icon: Action["icon"], items: CollectionRow[], reason?: string) => Action;
const mainActions = (act: Doer, items: CollectionRow[], more: Options["more"]) => (more ? more(items) : [act("project", "Add to project…", FolderPlus, items)]);

/** The rows of a list of collections and all that is done from them. The windows that this opens are `windows`. */
export function useCollectionRows({ list, toCollection, admin, more, onNavigate }: Options) {
  const star = useStarCollection();
  const shares = useAuthStore((s) => s.canShare());
  const chosen = useSelection(list.rows, (c) => c.id);
  const [only, setOnly] = useState(false);
  const [doing, setDoing] = useState<CollectionDoing | null>(null);
  const [left, setLeft] = useState<Partly<CollectionRow> | null>(null);
  const onDo = (what: CollectionDoing["what"], items: CollectionRow[]) => setDoing({ what, items });
  const act: Doer = (what, label, icon, items, reason) => ({ id: what, label, icon, reason, onSelect: () => onDo(what, items) });
  const showsOnly = only && chosen.items.length > 0;
  const rows = showsOnly ? chosen.items : list.rows;

  const starOf = (c: CollectionRow): Partial<ListRow> => ({
    starred: c.starred,
    onStar: () => star.mutate({ id: c.id, on: !c.starred }, { onError: (e) => toast({ text: `Your favorites could not be updated. ${e.message}` }) }),
  });
  const rowOf = (c: CollectionRow): ListRow => {
    const give = mayGiveCollection(c, admin);
    const to = toCollection(c.id);
    return {
      id: c.id,
      name: c.name,
      href: inBase(to),
      onOpen: () => onNavigate(to),
      after: c.assets === 0 && <Badge variant="outline">Empty</Badge>,
      line: [plural(c.assets, "asset"), <When key="at" at={c.updated_at} />, c.mine ? "You" : <OwnerWords key="owner" row={c} nameOf={list.nameOf} />],
      ...(!more && starOf(c)),
      actions: [
        c.may_change ? [{ id: "edit", label: "Edit", icon: Pencil, onSelect: () => onNavigate(`${to}/edit`) }] : [],
        [...mainActions(act, [c], more), ...(give && shares ? [act("share", "Share…", Share2, [c])] : [])],
      ],
      destructive: give ? [act("trash", "Move to Trash…", Trash2, [c])] : [],
      picture: <CollectionPicture first={c.first} />,
      card: { line: `${plural(c.assets, "asset")} · ${c.mine ? "You" : list.nameOf(c.owner_email)}`, foot: <When at={c.updated_at} /> },
    };
  };

  const owners = chosen.items.some((c) => mayGiveCollection(c, admin)) ? undefined : "Only the owner can do this";
  const selection: ListSelection = {
    ids: chosen.ids,
    onChange: (ids) => { chosen.onChange(ids); if (ids.size === 0) setOnly(false); },
    max: MOST,
    actions: [[...mainActions(act, chosen.items, more), ...(shares ? [act("share", "Share…", Share2, chosen.items, owners)] : [])]],
    destructive: [act("trash", "Move to Trash…", Trash2, chosen.items, owners)],
    only: showsOnly,
    onOnly: setOnly,
  };

  const show = (items: CollectionRow[]) => {
    chosen.onItems(items);
    setOnly(true);
    setLeft(null);
  };
  const windows: ReactNode = doing && (
    <CollectionWindow
      doing={doing}
      admin={admin}
      away={awayFrom(list.rows, chosen.items, doing)}
      onClose={() => setDoing(null)}
      onDone={(applied, part) => {
        if (doing.what === "trash") chosen.drop(applied);
        setDoing(null);
        setLeft(part);
      }}
      onNavigate={onNavigate}
    />
  );
  return { rows, onDo, total: showsOnly ? rows.length : list.total, rowOf, selection, windows, drop: chosen.drop, left: left && <PartlyDone left={left} nouns={COLLECTIONS} onShow={show} onHide={() => setLeft(null)} /> };
}
