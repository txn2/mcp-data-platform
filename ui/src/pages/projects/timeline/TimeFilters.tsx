import { useState } from "react";
import { SheetButtons } from "../parts";
import { Workflow } from "lucide-react";

import { useNames } from "@/api/portal/hooks/names";
import { AUTOMATIONS, useTimelineCount, type TimelineChoice } from "@/api/portal/hooks/projectTimeline";
import { CheckField, ChecksField } from "@/components/ui/choice-field";
import { PickManyField } from "@/components/ui/picker";
import { Sheet } from "@/components/ui/sheet";
import type { PickItem, PickSource } from "@/lib/picker";
import { sayCount } from "@/lib/values";
import { useMe } from "../work/usePeople";
import { sayWhat, type ToolsProps } from "./timeAsked";
import { askedOf, KINDS, kindOf, plainSum } from "./timeWords";

const inThisTime = (n: number) => `${sayCount(n)} in this time`;

/** What the timeline is narrowed to: kinds of things, kinds of change, and who did it. */
export function TimeFilters({ project, look, phone, offered, hasSubs, onLook, onClose }: ToolsProps & { onClose: () => void }) {
  const [now, setNow] = useState({ kinds: look.kinds, what: look.what, who: look.who, wrong: look.wrong, sub: look.sub });
  const put = (more: Partial<typeof now>) => setNow({ ...now, ...more });
  const count = useTimelineCount(project, askedOf({ ...look, ...now }), true);
  const said = count.data && plainSum(count.data);
  const kinds = KINDS.filter((k) => now.kinds.includes(k.id) || offered?.kinds.some((o) => o.value === k.id));
  const what = (offered?.what ?? []).map((w): PickItem => ({ id: w.value, name: sayWhat(w.value, offered), detail: inThisTime(w.count), icon: kindOf(w.value.split(":")[0]!).icon }));
  const people = usePeople(offered?.people ?? []);
  return (
    <Sheet
      open
      kind="small"
      title="Filters"
      dirty={false}
      onClose={onClose}
      onSubmit={() => { onLook({ ...now, cell: null }); onClose(); }}
      footer={<SheetButtons onClose={onClose}>{sayShow(said)}</SheetButtons>}
    >
      <ChecksField label="Kind of item" value={now.kinds} onChange={(k) => put({ kinds: k })} options={kinds.map((k) => ({ value: k.id, label: `${k.label} (${sayCount(offered?.kinds.find((o) => o.value === k.id)?.count ?? 0)})` }))} />
      <PickManyField label="Activity" empty="Any change" source={source("kind of change", "kinds of change", "Search, such as “released”", what)} known={what} value={now.what} onChange={(v) => put({ what: v })} />
      <PickManyField label="Who did it" empty="Anyone" source={source("person", "people", "Search people", people)} known={people} value={now.who} onChange={(v) => put({ who: v })} />
      <CheckField label="Failed runs and rollbacks only" value={now.wrong} onChange={(v) => put({ wrong: v })} />
      {hasSubs && phone && <CheckField label="Also what happened in sub-projects" value={now.sub} onChange={(v) => put({ sub: v })} />}
    </Sheet>
  );
}

const sayShow = (said?: string) => (said === "Nothing" ? "Nothing fits" : `Show ${said ?? "it"}`);

const source = (one: string, many: string, placeholder: string, items: PickItem[]): PickSource => ({ word: [one, many], placeholder, items });

function usePeople(offered: TimelineChoice[]): PickItem[] {
  const me = useMe();
  const names = useNames(offered.map((o) => o.value).filter((v) => v !== AUTOMATIONS));
  return offered.map(({ value, count }) => {
    if (value === AUTOMATIONS) return { id: value, name: "Automations", detail: inThisTime(count), icon: Workflow };
    const name = names[value.toLowerCase()] ?? value;
    return { id: value, name: value.toLowerCase() === me ? `${name}, you` : name, detail: inThisTime(count), email: value };
  });
}
