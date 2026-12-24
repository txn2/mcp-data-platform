import { ListField } from "@/components/ui/choice-field";
import { DateTimeField } from "@/components/ui/date-field";
import { sayDay } from "@/lib/accessDay";
import { endOf, LIFETIMES, type LinkEnd } from "./model";

const OPTIONS = [...LIFETIMES.map(({ value, label }) => ({ value, label })), { value: "date" as const, label: "On a date…" }];

/** When a link stops working: the one control for it, wherever a link is given an end. */
export function LinkEndField({ value, onChange }: { value: LinkEnd; onChange: (end: LinkEnd) => void }) {
  const at = value.after === "date" ? null : endOf(value, Date.now());
  return (
    <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-3">
      <ListField label="Link stops working" required value={value.after} onChange={(after) => onChange({ ...value, after })} options={OPTIONS} help={at ? `Stops working ${sayDay(at)}, your time.` : undefined} />
      {value.after === "date" && <DateTimeField label="Date and time" required when="future" value={value.date} onChange={(date) => onChange({ ...value, date })} />}
    </div>
  );
}
