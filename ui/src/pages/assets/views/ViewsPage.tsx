import { useMemo, useState } from "react";
import { Copy, ListFilter, Pencil, Share2, Trash2 } from "lucide-react";

import { useFilterGroups, type AttributeGroup } from "@/api/portal/hooks/attributes";
import { lookOfView, useStarView, useViewList, type ViewRow } from "@/api/portal/hooks/viewList";
import { Button } from "@/components/ui/button";
import { ListPage, type ListColumn, type ListFilter as Filter, type ListRow } from "@/components/ui/list";
import { When } from "@/components/ui/values";
import { inBase } from "@/lib/inApp";
import type { ListState, Nouns } from "@/lib/list";
import { toast } from "@/lib/toast";
import { useListAddress } from "@/lib/useListAddress";
import { sayWhen } from "@/lib/values";
import { ScopeSwitch } from "../list/AssetsPage";
import { AssetsFrame, type PageProps } from "../parts/AssetsFrame";
import { allFilters, LAYOUTS, layoutWord, saysFilters, whoHas } from "./viewWords";
import { ViewWindow, type ViewDoing } from "./ViewWindows";

const VIEWS: Nouns = ["view", "views"];
const NONE: Record<string, [string, string]> = {
  "": ["No views yet", "Save the filters you use often, such as published reports tagged “weekly”, and open them here with one press."],
  mine: ["You have not made a view yet", "Save the filters you use often, such as published reports tagged “weekly”, and open them here with one press."],
  shared: ["No view is shared with you yet", "Views that other people share with you appear here."],
};

type NameOf = (email: string) => string;

/** What a view shows, in one line. */
export function filtersInWords(v: ViewRow, nameOf: NameOf, groups?: AttributeGroup[]): string {
  const { q, filters } = lookOfView(v);
  return saysFilters(allFilters({ q, filters }), { nameOf, names: v.list?.names, groups }).map((f) => f.text).join(" · ") || "All assets";
}

const columnsOf = (nameOf: NameOf, groups?: AttributeGroup[]): ListColumn<ViewRow>[] => [
  { id: "filters", label: "Filters", text: (v) => filtersInWords(v, nameOf, groups), width: 280 },
  { id: "owner", label: "Owner", text: (v) => nameOf(v.owner_email), width: 130, order: "text" },
  { id: "access", label: "Who can open it", text: whoHas, width: 140 },
  { id: "layout", label: "Layout", text: (v) => layoutWord(v.layout), width: 120 },
  { id: "updated", label: "Updated", text: (v) => sayWhen(new Date(v.updated_at)), cell: (v) => <When at={v.updated_at} />, width: 104, order: "time" },
  { id: "purpose", label: "Purpose", text: (v) => v.description || "None", width: 200, hidden: true },
  { id: "created", label: "Created", text: (v) => sayWhen(new Date(v.created_at)), cell: (v) => <When at={v.created_at} />, width: 104, order: "time", hidden: true },
];

const pathOf = (v: ViewRow) => `/views/${encodeURIComponent(v.id)}`;

function actionsOf(view: ViewRow, onDo: (doing: ViewDoing) => void): Pick<ListRow, "actions" | "destructive"> {
  const mine = view.permission === "owner";
  return {
    actions: [
      [
        ...(view.permission === "viewer" ? [] : [{ id: "edit", label: "Edit name and filters…", icon: Pencil, onSelect: () => onDo({ what: "edit", view }) }]),
        { id: "copy", label: "Duplicate…", icon: Copy, onSelect: () => onDo({ what: "duplicate", view }) },
      ],
      mine ? [{ id: "share", label: "Share…", icon: Share2, onSelect: () => onDo({ what: "share", view }) }] : [],
    ],
    destructive: mine ? [{ id: "delete", label: "Delete…", icon: Trash2, onSelect: () => onDo({ what: "delete", view }) }] : [],
  };
}

const filtersOf = (choices: ReturnType<typeof useViewList>["choices"]): Filter[] => [
  { id: "owner", label: "Owner", options: choices("owner") },
  { id: "layout", label: "Layout", options: choices("layout", (v) => LAYOUTS.find((l) => l.value === v)?.label) },
  { id: "starred", label: "Starred", kind: "only", options: choices("starred") },
  { id: "updated", label: "Updated", kind: "days", options: choices("updated") },
];

/** Saved sets of filters for Assets (#3358). */
export function ViewsPage({ currentPath, onNavigate }: PageProps) {
  const [state, onState] = useListAddress(currentPath, onNavigate);
  const list = useViewList(state);
  const star = useStarView();
  const groups = useFilterGroups("asset").data;
  const [doing, setDoing] = useState<ViewDoing | null>(null);
  const columns = useMemo(() => columnsOf(list.nameOf, groups), [list.nameOf, groups]);
  const [emptyTitle, empty] = NONE[state.filters.scope?.[0] ?? ""] ?? NONE[""]!;
  const rowOf = (v: ViewRow): ListRow => ({
    id: v.id,
    name: v.name,
    href: inBase(pathOf(v)),
    onOpen: () => onNavigate(pathOf(v)),
    line: [filtersInWords(v, list.nameOf, groups), layoutWord(v.layout), v.mine ? whoHas(v) : list.nameOf(v.owner_email)],
    starred: v.starred,
    onStar: () => star.mutate({ id: v.id, on: !v.starred }, { onError: (e) => toast({ text: `The star was not changed. ${e.message}` }) }),
    ...actionsOf(v, setDoing),
  });
  return (
    <AssetsFrame tab="views" onNavigate={onNavigate}>
      <ListPage
        {...list}
        title="Views"
        within="bar"
        parts={<ScopeSwitch label="Whose views" state={state} onState={(s: ListState) => onState(s)} counts={list.query.data?.filters.scope ?? []} />}
        partFilter="scope"
        nouns={VIEWS}
        icon={ListFilter}
        state={state}
        onState={onState}
        startSort={{ key: "updated", dir: "desc" }}
        columns={columns}
        rowOf={rowOf}
        filters={filtersOf(list.choices)}
        searchLabel="Search views"
        wraps
        action={<Button type="button" onClick={() => setDoing({ what: "new" })}>New view</Button>}
        emptyTitle={emptyTitle}
        empty={empty}
      />
      {doing && <ViewWindow doing={doing} onClose={() => setDoing(null)} onSaved={(v, made) => { setDoing(null); if (made) onNavigate(pathOf(v)); }} />}
    </AssetsFrame>
  );
}
