import { useState } from "react";
import { ArrowLeft, Check, ChevronRight, X } from "lucide-react";

import type { ListedAttribute } from "@/api/portal/hooks/projectList";
import { SearchInput } from "@/components/patterns/SearchInput";
import { Button } from "@/components/ui/button";
import { FilterChoices, type FilterChoice } from "@/components/ui/list-filters";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Say } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { sayTotal, type Nouns } from "@/lib/list";
import { cn } from "@/lib/utils";
import { plural } from "@/lib/values";
import { DURATION_FORMS, minutesOf } from "./duration";
import { isTurned, MAX_ATTRIBUTES, NOT_FILLED_IN, readEnds, sayChosen, writeEnds, type Ends } from "./attributeList";

// The filter for what the things in a list hold. It stays open, so several can
// be set in one go, and shows how many each value would leave.

export interface AttributeFilterProps {
  attributes: ListedAttribute[];
  /** What is chosen, by filter. Those of attributes are read out of it. */
  filters: Record<string, string[]>;
  onFilters: (filters: Record<string, string[]>) => void;
  /** The values of a filter, with how many each would leave. */
  choices: (filter: string) => FilterChoice[];
  nouns: Nouns;
  total: number;
  /** What does not follow from the filter itself, such as what is left out. */
  note?: string;
}

const isOn = (filters: Record<string, string[]>, a: ListedAttribute) => (filters[a.name]?.length ?? 0) > 0;

export function AttributeFilterButton(props: AttributeFilterProps) {
  const [open, setOpen] = useState(false);
  const used = props.attributes.filter((a) => isOn(props.filters, a)).length;
  if (props.attributes.length === 0) return null;
  return (
    <>
      <Button type="button" variant="outline" aria-haspopup="dialog" className={cn(used > 0 && "border-primary bg-selected")} onClick={() => setOpen(true)}>
        Attributes
        {used > 0 && <span className="rounded-full bg-primary px-1.5 text-xs font-semibold text-primary-foreground">{used}<span className="sr-only"> chosen</span></span>}
      </Button>
      {open && <FilterSheet {...props} onClose={() => setOpen(false)} />}
    </>
  );
}

function FilterSheet({ onClose, ...props }: AttributeFilterProps & { onClose: () => void }) {
  const { attributes, filters, onFilters, nouns, total, note } = props;
  const [name, setName] = useState<string | null>(null);
  const one = attributes.find((a) => a.name === name);
  const on = attributes.filter((a) => isOn(filters, a));
  const set = (id: string, values: string[]) => onFilters({ ...filters, [id]: values });
  const clear = () => onFilters(Object.fromEntries(Object.entries(filters).filter(([id]) => !on.some((a) => a.name === id))));
  return (
    <Sheet
      open
      onClose={onClose}
      dirty={false}
      startAt="title"
      title={one ? one.label : "Filter by attribute"}
      about={one ? undefined : `Attributes of the ${nouns[0]}, such as a phase or a billing code`}
      footer={
        <>
          {on.length > 0 && <Button type="button" variant="outline" onClick={clear}>Clear all</Button>}
          <Button type="button" onClick={onClose}>{total === 0 ? "No matches" : `Show ${sayTotal(total, nouns)}`}</Button>
        </>
      }
    >
      {one && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" onClick={() => setName(null)}><ArrowLeft aria-hidden />All attributes</Button>}
      {on.length > 0 && (
        <ul aria-label="Attributes in use" className="flex flex-wrap gap-1.5">
          {on.map((a) => (
            <li key={a.name}>
              <Button type="button" variant="outline" aria-label={`Remove ${a.label}`} className="max-w-full" onClick={() => set(a.name, [])}>
                <span className="truncate">{a.label}: {filters[a.name]!.slice(0, 2).map((v) => sayChosen(a, v, props.choices(a.name))).join(" or ")}{filters[a.name]!.length > 2 && ` and ${filters[a.name]!.length - 2} more`}</span><X aria-hidden />
              </Button>
            </li>
          ))}
        </ul>
      )}
      {one ? <Values attribute={one} {...props} onChange={(v) => set(one.name, v)} /> : <Names {...props} full={on.length >= MAX_ATTRIBUTES} onChoose={setName} />}
      {note && <p className="text-muted-foreground">{note}</p>}
    </Sheet>
  );
}

function Names({ attributes, filters, nouns, full, onChoose }: AttributeFilterProps & { full: boolean; onChoose: (name: string) => void }) {
  const [find, setFind] = useState("");
  const asked = find.trim().toLowerCase();
  const found = attributes.filter((a) => `${a.label} ${a.group}`.toLowerCase().includes(asked));
  const groups = [...new Set(found.map((a) => a.group))];
  const says = (a: ListedAttribute, off: boolean) => {
    if (a.held === 0) return `Not used by any ${nouns[0]}`;
    return off ? "The limit is ten filters. Remove one first" : `${plural(a.held, nouns[0], nouns[1])} ${a.held === 1 ? "has" : "have"} this attribute`;
  };
  return (
    <>
      <SearchInput type="search" aria-label="Search attributes" placeholder="Search attributes" value={find} onChange={(e) => setFind(e.target.value)} />
      {groups.map((g) => (
        <section key={g}>
          <h3 className="font-semibold">{g}</h3>
          <ul>
            {found.filter((a) => a.group === g).map((a) => {
              const on = isOn(filters, a);
              const off = full && !on;
              return (
                <li key={a.name} className="border-b last:border-b-0">
                  <Button type="button" variant="ghost" wrap aria-disabled={off || undefined} className={cn("w-full justify-start px-1 py-1.5 text-left", off && "opacity-55")} onClick={() => !off && onChoose(a.name)}>
                    <span className="grid min-w-0 flex-1">
                      <b className="wrap-anywhere">{a.label}</b>
                      <span className="font-normal text-muted-foreground">{says(a, off)}</span>
                    </span>
                    {on && <span className="inline-flex items-center gap-1 text-xs"><Check aria-hidden className="size-3.5" />Active</span>}
                    <ChevronRight aria-hidden />
                  </Button>
                </li>
              );
            })}
          </ul>
        </section>
      ))}
      {groups.length === 0 && <Say title={`No attributes match “${find.trim().slice(0, 40)}”`} small />}
    </>
  );
}

function Values({ attribute: a, filters, choices, nouns, onChange }: AttributeFilterProps & { attribute: ListedAttribute; onChange: (values: string[]) => void }) {
  const chosen = filters[a.name] ?? [];
  const all = choices(a.name);
  const none = all.find((o) => o.value === "");
  const values = all.filter((o) => o.value !== "").map((o) => ({ ...o, label: sayChosen(a, o.value, all) }));
  if (a.range) return <Between attribute={a} chosen={chosen} none={none} onChange={onChange} />;
  if (values.length === 0 && !none) return <p className="text-muted-foreground">None of the {nouns[1]} shown has attributes.</p>;
  return <FilterChoices filter={{ id: a.name, label: a.label, options: [...values, ...(none ? [{ ...none, label: NOT_FILLED_IN }] : [])] }} chosen={chosen} onChange={onChange} />;
}

const CURRENCIES = ["USD", "EUR", "GBP", "CAD", "JPY", "CHF", "MXN"];

/** Two ends, for amounts, numbers and days. Either may be left empty. */
function Between({ attribute: a, chosen, none, onChange }: { attribute: ListedAttribute; chosen: string[]; none?: FilterChoice; onChange: (values: string[]) => void }) {
  const [ends, setEnds] = useState<Ends>(() => readEnds(chosen.find((v) => readEnds(v))) ?? { from: "", to: "", currency: a.type === "money" ? (a.currency ?? "USD") : undefined });
  const blank = chosen.includes("");
  const isDay = a.type === "date";
  const isLength = a.type === "duration";
  const tell = (next: Ends, withBlank = blank) => {
    setEnds(next);
    const reads = (v: string) => (isLength ? minutesOf(v) !== null : !Number.isNaN(Number(v)));
    const whole = (v: string) => v === "" || (isDay ? v >= "1900" : reads(v));
    if (whole(next.from) && whole(next.to)) onChange([...writeEnds(a, next), ...(withBlank ? [""] : [])]);
  };
  const box = (key: "from" | "to", label: string) => (
    <label className="grid min-w-0 flex-1 gap-1 text-muted-foreground">
      {label}
      <Input type={isDay ? "date" : "text"} inputMode={isDay || isLength ? undefined : "decimal"} placeholder={isLength ? "1h 30m" : undefined} value={ends[key]} onChange={(e) => tell({ ...ends, [key]: isDay || isLength ? e.target.value : e.target.value.replace(/[^\d.]/g, "") })} />
    </label>
  );
  return (
    <div className="grid gap-3">
      <div className="flex flex-wrap gap-2">{box("from", isDay ? "First day" : "From")}{box("to", isDay ? "Last day" : "To")}</div>
      {a.type === "money" && (
        <div className="flex items-center gap-2">
          <span>Only amounts in</span>
          <Select value={ends.currency} onValueChange={(currency) => tell({ ...ends, currency })}>
            <SelectTrigger aria-label="Currency"><SelectValue /></SelectTrigger>
            <SelectContent>{CURRENCIES.map((c) => <SelectItem key={c} value={c}>{c}</SelectItem>)}</SelectContent>
          </Select>
        </div>
      )}
      <p role="status" className="text-muted-foreground empty:hidden">{isTurned(a, ends) ? `The first is ${isDay ? "later" : "larger"} than the second. The two values will be swapped.` : ""}</p>
      {isLength && <p className="text-muted-foreground">{DURATION_FORMS}</p>}
      <p className="text-muted-foreground">Leave one of them empty for {isDay ? "“before” or “after”" : "“at most” or “at least”"}.</p>
      {none && <FilterChoices filter={{ id: a.name, label: a.label, options: [{ ...none, label: NOT_FILLED_IN }] }} chosen={blank ? [""] : []} onChange={(v) => tell(ends, v.length > 0)} />}
    </div>
  );
}
