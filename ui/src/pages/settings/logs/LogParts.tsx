import { useState } from "react";

import type { Connectable } from "@/api/admin/hooks/logs";
import { LOG_TARGETS } from "@/api/portal/hooks/logs";
import { TARGET_WORDS } from "@/components/logs/logWords";
import { ChecksField, ListField } from "@/components/ui/choice-field";
import { TextField } from "@/components/ui/text-field";
import { budgetChoices, PERCENTAGES, whyNoBudget, type LogDraft } from "./logDraft";

interface Props {
  draft: LogDraft;
  set: (part: Partial<LogDraft>) => void;
}

const wordless = (name: string) => (/[\p{L}\p{N}]/u.test(name) ? "" : "Enter a name with at least one letter or number.");

export const LogTop = ({ draft, set }: Props) => (
  <>
    <TextField label="Name" required missing="Enter a name." max={80} check={wordless} value={draft.label} onChange={(label) => set({ label })} />
    <TextField label="Description" max={500} value={draft.description} onChange={(description) => set({ description })} />
  </>
);

const NONE = "-";

/** What it is recorded on, in which projects, by whom, and what it is compared with. */
export function LogRules({ draft, set, connectable }: Props & { connectable: Connectable[] }) {
  return (
    <>
      <div className="grid items-start gap-5 @2xl:grid-cols-2">
        <ChecksField label="Recorded on" required value={draft.on} onChange={(on) => set({ on })} options={LOG_TARGETS.map((value) => ({ value, label: TARGET_WORDS[value].many }))} />
        <ListField label="Projects" required value={draft.every_project ? "every" : "chosen"} onChange={(v) => set({ every_project: v === "every" })} options={[{ value: "every", label: "All projects" }, { value: "chosen", label: "Selected by a Lead" }]} />
      </div>
      <div className="grid items-start gap-5 @2xl:grid-cols-2">
        <ListField label="Can record for others" required value={draft.others} onChange={(others) => set({ others })} options={[{ value: "leads", label: "Leads" }, { value: "members", label: "Every Member" }]} />
        <Budget draft={draft} set={set} connectable={connectable} />
      </div>
    </>
  );
}

function Budget({ draft, set, connectable }: Props & { connectable: Connectable[] }) {
  const choices = budgetChoices(draft, connectable);
  const now = choices.find((c) => c.field === draft.budget?.field && c.attribute === draft.budget.attribute);
  const choose = (value: string) => {
    const c = choices.find((x) => x.value === value);
    set({ budget: c ? { field: c.field, attribute: c.attribute } : null });
  };
  return (
    <div className="grid gap-5">
    <ListField
      label="Budget" help="Compares what is recorded with an attribute of the project, epic or work item." reason={whyNoBudget(draft, choices) || undefined}
      value={now?.value ?? NONE} onChange={choose} options={[{ value: NONE, label: "None" }, ...choices.map(({ value, label }) => ({ value, label }))]}
    />
    {draft.budget && <TellAt draft={draft} set={set} />}
    </div>
  );
}

/** When people are told how much of the budget is used (#3738). An assistant can have set other percentages than those offered here: they stay. */
function TellAt({ draft, set }: Props) {
  const [saved] = useState(draft.tell);
  const all = [...new Set([...PERCENTAGES, ...saved])].sort((a, b) => a - b);
  return (
    <ChecksField
      label="Send a notification at" help="To the Leads of the project, and to the assignee of the work item or the owner of the epic. Each percentage is sent once."
      value={draft.tell.map(String)} onChange={(tell) => set({ tell: tell.map(Number) })} options={all.map((p) => ({ value: String(p), label: `${p}%` }))}
    />
  );
}
