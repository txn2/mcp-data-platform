import { useState } from "react";
import { SheetButtons } from "../parts";

import { useNames } from "@/api/portal/hooks/names";
import type { Epic, WorkItem } from "@/api/portal/hooks/work";
import { ChecksField, SegmentField } from "@/components/ui/choice-field";
import { PickManyField } from "@/components/ui/picker";
import { Sheet } from "@/components/ui/sheet";
import { UserX } from "lucide-react";
import type { PickItem, PickSource } from "@/lib/picker";
import { compareNames } from "@/lib/sortByName";
import { plural } from "@/lib/values";
import { epicItem, epicSource } from "./epicSource";
import { DUE_CHOICES, fits, STATES, type WorkFilter } from "./workWords";

const NOBODY: PickItem = { id: "none", name: "Unassigned", detail: "No assignee", icon: UserX };

/** Whoever has work here, the reader first, and nobody. */
export function useDoers(items: WorkItem[], me: string): PickItem[] {
  const emails = [...new Set(items.map((x) => x.assignee ?? "").filter((e) => e && e.toLowerCase() !== me))];
  const names = useNames(emails);
  const others = emails.map((e): PickItem => ({ id: e, name: names[e.toLowerCase()] ?? e, detail: e, email: e })).sort((a, b) => compareNames(a.name, b.name));
  return [{ id: "me", name: "You", detail: me, email: me }, ...others, NOBODY];
}

const doerSource = (items: PickItem[]): PickSource => ({ word: ["person", "people"], placeholder: "Search people", items });

/** What the board and the list are narrowed to. */
export function FilterSheet({ filter, items, held, epics, me, onFilter, onClose }: {
  filter: WorkFilter;
  items: WorkItem[];
  /** The ones that fit the attributes chosen. */
  held?: ReadonlySet<string>;
  epics: Epic[];
  me: string;
  onFilter: (filter: WorkFilter) => void;
  onClose: () => void;
}) {
  const [now, setNow] = useState(filter);
  const people = useDoers(items, me);
  const put = (more: Partial<WorkFilter>) => setNow({ ...now, ...more });
  const n = items.filter(fits(now, me, held)).length;
  return (
    <Sheet
      open
      kind="small"
      title="Filters"
      dirty={false}
      onClose={onClose}
      onSubmit={() => { onFilter(now); onClose(); }}
      footer={<SheetButtons onClose={onClose}>{n > 0 ? `Show ${plural(n, "work item")}` : "No matches"}</SheetButtons>}
    >
      <PickManyField label="Epic" empty="Any epic" source={epicSource(epics)} known={epics.map((e) => epicItem(e))} value={now.epics} onChange={(v) => put({ epics: v })} />
      <PickManyField label="Assignee" empty="Anyone" source={doerSource(people)} known={people} value={now.people} onChange={(v) => put({ people: v })} />
      <SegmentField label="Due" value={now.due} onChange={(due) => put({ due })} options={DUE_CHOICES} />
      <ChecksField label="Status" value={now.states} onChange={(v) => put({ states: v })} options={STATES.map((s) => ({ value: s.id, label: s.title }))} />
    </Sheet>
  );
}
