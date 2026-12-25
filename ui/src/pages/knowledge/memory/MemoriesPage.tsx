import { useState } from "react";
import { Brain, EyeOff } from "lucide-react";

import { useListViews } from "@/api/portal/hooks/listViews";
import { useMemories, type Memory } from "@/api/portal/hooks/memories";
import { ListPage, type ListColumn, type ListRow } from "@/components/ui/list";
import { Status } from "@/components/ui/status";
import { Gap } from "@/components/ui/values";
import { inBase } from "@/lib/inApp";
import { useListAddress } from "@/lib/useListAddress";
import { sayWhen } from "@/lib/values";
import { explained } from "../insights/words";
import { KnowledgeFrame, type KnowledgePageProps } from "../parts/KnowledgeFrame";
import { memoryPath } from "./address";
import { memoryMenu, useMemoryActions } from "./useMemoryActions";
import { aboutText, KIND, STATUS } from "./words";

const MOST = 500;

const COLUMNS: ListColumn<Memory>[] = [
  { id: "status", label: "Status", text: (m) => STATUS[m.status].word, cell: (m) => <Status word={STATUS[m.status].word} />, width: 170, order: "text" },
  { id: "since", label: "Since", text: (m) => sayWhen(new Date(m.since)), width: 104, order: "time" },
  { id: "kind", label: "Kind", text: (m) => KIND[m.kind].word, width: 150, order: "text" },
  { id: "table", label: "About", text: aboutText, cell: (m) => (m.tables.length === 0 ? <Gap kind="none" /> : aboutText(m)), width: 150, order: "text" },
];

/** What the reader's assistant remembers about them (#3341). */
export function MemoriesPage({ currentPath, onNavigate }: KnowledgePageProps) {
  const [state, onState] = useListAddress(currentPath, onNavigate);
  const list = useMemories(state);
  const views = useListViews("memories", []);
  const actions = useMemoryActions();
  const [chosen, setChosen] = useState<ReadonlySet<string>>(new Set());

  const rowOf = (memory: Memory): ListRow => {
    const path = memoryPath(memory.id, state);
    const menu = memoryMenu(memory, actions);
    return {
      id: memory.id,
      name: memory.name,
      href: inBase(path),
      onOpen: () => onNavigate(path),
      line: [<Status key="status" word={STATUS[memory.status].word} />, sayWhen(new Date(memory.since)), KIND[memory.kind].word],
      actions: [menu.actions],
      destructive: menu.destructive,
    };
  };

  return (
    <KnowledgeFrame tab="memory" onNavigate={onNavigate}>
      <ListPage
        {...list}
        within="tab"
        title="Memory"
        holds="The memories"
        nouns={["memory", "memories"]}
        icon={Brain}
        state={state}
        onState={onState}
        startSort={{ key: "since", dir: "desc" }}
        nameLabel="What it remembers"
        ranked={false}
        columns={COLUMNS}
        rowOf={rowOf}
        wraps
        filters={[
          { id: "status", label: "Status", options: explained(STATUS, list.choices("status")) },
          { id: "kind", label: "Kind", options: explained(KIND, list.choices("kind")) },
          { id: "table", label: "Table", options: list.choices("table") },
          { id: "since", label: "Since", kind: "days", options: list.choices("since") },
        ]}
        searchLabel="Search memories and their tables"
        views={views}
        selection={{
          ids: chosen,
          onChange: setChosen,
          max: MOST,
          running: actions.forgetting ? "Forgetting…" : undefined,
          actions: [[{ id: "forget", label: "Forget", icon: EyeOff, onSelect: () => actions.forgetMany([...chosen], () => setChosen(new Set())) }]],
        }}
        emptyTitle="Your assistant remembers nothing yet"
        empty="While you work, it notes what will help you next time. You can also tell it: “Remember that I want the exact number at the end of each bar.” Here you can correct or forget each one."
      />
      {actions.dialogs}
    </KnowledgeFrame>
  );
}
