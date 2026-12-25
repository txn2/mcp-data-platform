import { Trash2, Undo2 } from "lucide-react";

import { usePagesTrash, type TrashedPage } from "@/api/portal/hooks/pages";
import { ListPage, type ListColumn, type ListRow } from "@/components/ui/list";
import { inBase } from "@/lib/inApp";
import { toast } from "@/lib/toast";
import { useListAddress } from "@/lib/useListAddress";
import { plural, sayWhen } from "@/lib/values";
import { KnowledgeFrame, type KnowledgePageProps } from "../parts/KnowledgeFrame";
import { messageOf } from "../parts/sending";
import { pagePath } from "./address";
import { usePageActions } from "./usePageActions";
import { sayFrom, saysOf } from "./words";

const NOUNS = ["page", "pages"] as const;

const stays = (p: TrashedPage) => {
  if (p.hidden) return "Hidden until it is brought back";
  if (p.days_left === undefined) return "Until it is restored";
  return p.days_left === 0 ? "Goes today" : plural(p.days_left, "day");
};

const COLUMNS: ListColumn<TrashedPage>[] = [
  { id: "deleted", label: "Deleted", text: (p) => sayWhen(new Date(p.deleted_at)), width: 110, order: "time" },
  { id: "left", label: "Kept for", text: stays, width: 210 },
  { id: "from", label: "From", text: (p) => sayFrom(p.from, p.vendor), width: 130, order: "text" },
];

const STATE: Record<string, string> = { trash: "Deleted", hidden: "Hidden" };

/** Pages that were deleted, and the built-in ones that were hidden. Both come back from here. */
export function TrashPage({ currentPath, onNavigate }: KnowledgePageProps) {
  const [state, onState] = useListAddress(currentPath, onNavigate);
  const list = usePagesTrash(state);
  const { restore } = usePageActions();
  const days = list.query.data?.retention_days;

  const rowOf = (page: TrashedPage): ListRow => ({
    id: page.id,
    name: page.title,
    href: inBase(pagePath(page.id)),
    onOpen: () => onNavigate(pagePath(page.id)),
    line: [sayWhen(new Date(page.deleted_at)), stays(page)],
    actions: [[{
      id: "restore",
      label: page.hidden ? "Bring it back" : "Restore it",
      icon: Undo2,
      reason: page.may_restore ? undefined : "It belongs to a project that you can only read",
      onSelect: () => restore(page, page.hidden).catch((error: unknown) => toast({ text: `It was not restored: ${messageOf(error)}` })),
    }]],
  });

  return (
    <KnowledgeFrame tab="pages" about="Deleted pages, and built-in pages that were hidden." onNavigate={onNavigate}>
      <ListPage
        {...list}
        within
        title="Trash"
        holds="The deleted pages"
        nouns={NOUNS}
        icon={Trash2}
        intro={days ? `A deleted page is kept for ${days} days, and can be restored until then.` : "A deleted page is kept until somebody restores it."}
        state={state}
        onState={onState}
        startSort={{ key: "deleted", dir: "desc" }}
        nameLabel="Page"
        ranked={false}
        columns={COLUMNS}
        rowOf={rowOf}
        filters={[
          { id: "state", label: "State", options: list.choices("state", (v) => STATE[v]) },
          { id: "from", label: "From", options: list.choices("from", saysOf) },
          { id: "deleted", label: "Deleted", kind: "days", options: [] },
        ]}
        searchLabel="Search titles"
        emptyTitle="Trash is empty"
        empty="A page that somebody deletes is kept here for a while, so that it can be brought back."
      />
    </KnowledgeFrame>
  );
}
