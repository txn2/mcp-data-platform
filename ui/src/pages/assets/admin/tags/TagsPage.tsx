import { useState } from "react";
import { Check, Filter, Merge, Pencil, Tag as TagIcon, X } from "lucide-react";

import { useTags, type Tag } from "@/api/admin/hooks/tags";
import type { Action } from "@/components/ui/action-menu";
import { ListPage, type ListColumn, type ListRow } from "@/components/ui/list";
import type { ListFilter } from "@/components/ui/list-filters";
import { inBase } from "@/lib/inApp";
import { EMPTY_LIST, toAddress, type Nouns } from "@/lib/list";
import { useListAddress } from "@/lib/useListAddress";
import { useSelection } from "@/lib/useSelection";
import { plural, sayCount } from "@/lib/values";
import type { PageProps } from "../../parts/AssetsFrame";
import { quoted } from "../../parts/words";
import { JoinTags, RemoveTags, RenameTag } from "./TagSheets";

const TAGS: Nouns = ["tag", "tags"];
const MOST = 100;

const waysOf = ({ spellings }: Tag) => (spellings.length < 2 ? "One spelling" : spellings.map((s) => `${s.tag} (${sayCount(s.count)})`).join(", "));

const COLUMNS: ListColumn<Tag>[] = [
  { id: "assets", label: "Assets", text: (t) => sayCount(t.count), width: 90, order: "amount", number: true },
  { id: "spellings", label: "Spellings", text: waysOf, cell: (t) => (t.spellings.length < 2 ? <span className="text-muted-foreground">One spelling</span> : <span className="truncate" title={waysOf(t)}>{waysOf(t)}</span>), width: 230, order: "amount" },
  { id: "looks_like", label: "Similar to", text: (t) => t.looks_like ?? "", width: 170, order: "text" },
];

type Doing = { what: "rename" | "join" | "remove"; tags: Tag[]; stays?: string };

/** The tags on the assets of everybody (#3452): correcting them, putting them together, and taking them off. */
export function TagsPage({ currentPath, onNavigate }: PageProps) {
  const [state, onState] = useListAddress(currentPath, onNavigate);
  const list = useTags(state);
  const chosen = useSelection(list.rows, (t) => t.tag);
  const [doing, setDoing] = useState<Doing | null>(null);
  const act = (id: string, label: string, icon: Action["icon"], does: Doing, reason?: string): Action => ({ id, label, icon, reason, onSelect: () => setDoing(does) });

  const rowOf = (t: Tag): ListRow => {
    const assets = `/admin/assets${toAddress({ ...EMPTY_LIST, filters: { tag: [t.tag] } })}`;
    const like = t.looks_like;
    return {
      id: t.tag,
      name: t.tag,
      href: inBase(assets),
      onOpen: () => onNavigate(assets),
      line: [plural(t.count, "asset"), ...(t.spellings.length > 1 ? [`Spelled ${waysOf(t)}`] : []), ...(like ? [`Similar to ${quoted(like)}`] : [])],
      actions: [
        [{ id: "show", label: t.count === 1 ? "Show asset" : `Show ${sayCount(t.count)} assets`, icon: Filter, onSelect: () => onNavigate(assets) }],
        [
          ...(like ? [act("to", `Merge with ${quoted(like)}…`, Merge, { what: "join", tags: [t], stays: like })] : []),
          act("rename", "Rename…", Pencil, { what: "rename", tags: [t] }),
          ...(t.spellings.length > 1 ? [act("way", "Use one spelling…", Check, { what: "rename", tags: [t] })] : []),
          act("join", like ? "Merge with another tag…" : "Merge with…", Merge, { what: "join", tags: [t] }, list.all === 1 ? "There is no other tag" : undefined),
        ],
      ],
      destructive: [act("remove", `Remove from ${plural(t.count, "asset")}…`, X, { what: "remove", tags: [t] })],
    };
  };

  const only = (id: string, label: string): ListFilter => ({ id, label, kind: "only", options: list.choices(id) });
  const window = doing && { tags: doing.tags, onClose: () => setDoing(null), onDone: () => { setDoing(null); chosen.onItems([]); } };
  return (
    <>
      <ListPage
        {...list}
        title="Tags"
        nouns={TAGS}
        icon={TagIcon}
        intro="Tags used on assets. Tags are not case-sensitive. Tables and resources have separate tags."
        nameLabel="Tag"
        state={state}
        onState={onState}
        startSort={{ key: "assets", dir: "desc" }}
        columns={COLUMNS}
        rowOf={rowOf}
        filters={[only("looks_like", "Similar to another tag"), only("many_ways", "Several spellings"), only("one_asset", "Used once")].filter((f) => f.options.length > 0)}
        searchLabel="Search tags"
        selection={{
          ids: chosen.ids,
          onChange: chosen.onChange,
          max: MOST,
          actions: [[act("join", "Merge…", Merge, { what: "join", tags: chosen.items }, chosen.items.length < 2 ? "Select at least two tags" : undefined)]],
          destructive: [act("remove", "Remove from assets…", X, { what: "remove", tags: chosen.items })],
        }}
        emptyTitle="No tags yet"
        empty="Tags added to assets appear here."
      />
      {window && doing.what === "rename" && <RenameTag {...window} />}
      {window && doing.what === "join" && <JoinTags {...window} stays={doing.stays} />}
      {window && doing.what === "remove" && <RemoveTags {...window} />}
    </>
  );
}
