import { Plus, X } from "lucide-react";

import type { ProjectCondition } from "@/api/automations/of";
import { Button, IconButton } from "@/components/ui/button";
import { ChecksField, ListField } from "@/components/ui/choice-field";
import { TextField } from "@/components/ui/text-field";
import { CONDITIONS, PROJECT_EVENTS } from "../projectEvents";

const MOST = 5;

export interface EventsDraft {
  events: string[];
  only_when: ProjectCondition[];
}

/** What has to happen in the project, and what has to be so (#3740). */
export function EventFields({ value, onChange }: { value: EventsDraft; onChange: (next: Partial<EventsDraft>) => void }) {
  const { events, only_when: rows } = value;
  const put = (i: number, next: ProjectCondition) => onChange({ only_when: rows.map((r, at) => (at === i ? next : r)) });
  return (
    <>
      <ChecksField label="Start it when" required value={events} options={PROJECT_EVENTS} onChange={(next) => onChange({ events: next })} />
      <section aria-label="Only when" className="grid gap-2">
        <h3 className="font-semibold">Only when</h3>
        {rows.length === 0 && <p className="text-muted-foreground">It starts each time. Add a condition to narrow it, such as State is Blocked.</p>}
        {rows.map((r, i) => <Condition key={i} value={r} onChange={(next) => put(i, next)} onRemove={() => onChange({ only_when: rows.filter((_, at) => at !== i) })} />)}
        {rows.length < MOST && <Button type="button" variant="outline" className="justify-self-start" onClick={() => onChange({ only_when: [...rows, { what: "State", is: "Blocked" }] })}><Plus aria-hidden />Add condition</Button>}
      </section>
    </>
  );
}

function Condition({ value: { what, is }, onChange, onRemove }: { value: ProjectCondition; onChange: (next: ProjectCondition) => void; onRemove: () => void }) {
  const { values } = CONDITIONS.find((c) => c.value === what) ?? {};
  return (
    <div className="flex items-end gap-2">
      <ListField className="min-w-0 flex-1" label="What" required value={what} options={CONDITIONS.map(({ value, label }) => ({ value, label }))} onChange={(next) => onChange({ what: next, is: CONDITIONS.find((c) => c.value === next)?.values?.[0] ?? "" })} />
      {values
        ? <ListField className="min-w-0 flex-1" label="Is" required value={is} options={values.map((v) => ({ value: v, label: v }))} onChange={(next) => onChange({ what, is: next })} />
        : <TextField className="min-w-0 flex-1" label="Is" required value={is} onChange={(next) => onChange({ what, is: next })} />}
      <IconButton label={`Remove the condition on ${what}`} variant="ghost" onClick={onRemove}><X aria-hidden /></IconButton>
    </div>
  );
}
