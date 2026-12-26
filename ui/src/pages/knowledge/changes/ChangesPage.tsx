import { useState } from "react";
import { History, Undo2 } from "lucide-react";

import { useKnowledgeChanges, type KnowledgeChange } from "@/api/portal/hooks/knowledgeChanges";
import { useListViews } from "@/api/portal/hooks/listViews";
import { ListPage, type ListColumn, type ListRow } from "@/components/ui/list";
import { Status } from "@/components/ui/status";
import { inBase } from "@/lib/inApp";
import { useListAddress } from "@/lib/useListAddress";
import { sayWhen } from "@/lib/values";
import { explained, short } from "../insights/words";
import { KnowledgeFrame, type KnowledgePageProps } from "../parts/KnowledgeFrame";
import { iconOf, pathOf, TARGETS } from "../parts/targets";
import { changePath } from "./address";
import { UndoForm } from "./UndoForm";
import { kindOf, nameOf, sayCannot, STATUS } from "./words";

const LINE = 60;

/** What was written into pages, tables and terms from approved insights (#3340). */
export function ChangesPage({ currentPath, onNavigate }: KnowledgePageProps) {
  const [state, onState] = useListAddress(currentPath, onNavigate);
  const list = useKnowledgeChanges(state);
  const views = useListViews("knowledge-changes", []);
  const [undoing, setUndoing] = useState<KnowledgeChange | null>(null);

  const columns: ListColumn<KnowledgeChange>[] = [
    { id: "how", label: "How", text: (c) => c.how, width: 170, order: "text" },
    { id: "at", label: "When", text: (c) => sayWhen(new Date(c.at)), width: 104, order: "time" },
    { id: "changed_by", label: "Changed by", text: (c) => list.nameOf(c.changed_by), width: 124, order: "text" },
    { id: "approved_by", label: "Approved by", text: (c) => list.nameOf(c.approved_by), width: 140, order: "text", hidden: true },
    { id: "kind", label: "Kind", text: kindOf, width: 150, order: "text", hidden: true },
    { id: "status", label: "Status", text: (c) => STATUS[c.status].word, cell: (c) => <Status word={STATUS[c.status].word} />, width: 150, order: "text" },
  ];

  const rowOf = (change: KnowledgeChange): ListRow => {
    const path = changePath(change.id, state);
    const target = change.targets[0];
    const there = target && !target.state ? pathOf(target.reference) : null;
    const { word } = STATUS[change.status];
    const Icon = iconOf(change.kind);
    return {
      id: change.id,
      name: nameOf(change),
      href: inBase(path),
      onOpen: () => onNavigate(path),
      mark: <Icon aria-hidden className="size-4 shrink-0 text-muted-foreground" />,
      line: [...(change.status === "in_place" ? [] : [<Status key="status" word={word} />]), short(change.how, LINE), sayWhen(new Date(change.at)), list.nameOf(change.changed_by)],
      actions: [
        there ? [{ id: "target", label: `Open the ${kindOf(change).toLowerCase()}`, icon: Icon, onSelect: () => onNavigate(there) }] : [],
        change.status === "undone" ? [] : [{ id: "undo", label: "Undo this change…", icon: Undo2, reason: sayCannot(change), onSelect: () => setUndoing(change) }],
      ],
    };
  };

  return (
    <KnowledgeFrame tab="changes" onNavigate={onNavigate}>
      <ListPage
        {...list}
        within="tab"
        title="Changesets"
        holds="The changes"
        nouns={["change", "changes"]}
        icon={History}
        state={state}
        onState={onState}
        startSort={{ key: "at", dir: "desc" }}
        nameLabel="What was changed"
        ranked={false}
        columns={columns}
        rowOf={rowOf}
        wraps
        filters={[
          { id: "on", label: "Page, table or term", options: list.choices("on") },
          { id: "kind", label: "Kind", options: list.choices("kind", (v) => TARGETS[v as KnowledgeChange["kind"]]?.word) },
          { id: "changed_by", label: "Changed by", options: list.choices("changed_by") },
          { id: "status", label: "Status", options: explained(STATUS, list.choices("status")) },
          { id: "at", label: "When", kind: "days", options: list.choices("at") },
          { id: "approved_by", label: "Approved by", options: list.choices("approved_by") },
        ]}
        searchLabel="Search pages, tables and terms"
        views={views}
        emptyTitle="Nothing was changed yet"
        empty="When an assistant writes an approved insight into a page, a table or a term, the change is listed here. You can compare it, and undo it."
      />
      {undoing && <UndoForm change={undoing} onClose={() => setUndoing(null)} />}
    </KnowledgeFrame>
  );
}
