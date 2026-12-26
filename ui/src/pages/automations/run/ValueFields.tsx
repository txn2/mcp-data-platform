import { useMemo, useState } from "react";
import { Plug } from "lucide-react";

import type { Param } from "@/api/automations/one";
import { useConnectionChoices, useUsedValues } from "@/api/automations/values";
import { Button } from "@/components/ui/button";
import { ChecksField, ListField, SegmentField } from "@/components/ui/choice-field";
import { PickManyField, PickOneField } from "@/components/ui/picker";
import { NumberField } from "@/components/ui/quantity-field";
import { TextField } from "@/components/ui/text-field";
import type { PickItem, PickSource } from "@/lib/picker";
import { showNumber } from "@/lib/quantity";
import { plural } from "@/lib/values";
import { DayField, RangeField, type OneField } from "./DayFields";
import { ListOfValues } from "./ListOfValues";
import { asked, fits, isUsual, nameOf, sayAllowed, type Values } from "./values";

// One form for a run, a schedule, another handler and an earlier run (#3407).

interface FieldOf extends OneField {
  /** The automation that asks. */
  automation: string;
  used: unknown[];
}

const LISTED = 10;
const usual = (p: Param) => (p.required || p.default === undefined || p.default === "" ? "" : `If you leave it empty, ${p.type === "string" ? `“${String(p.default).slice(0, 60)}”` : typeof p.default === "number" ? showNumber(p.default) : String(p.default)} is used.`);
const helpOf = (p: Param, allowed = "") => [p.description, allowed, usual(p)].filter(Boolean).join(" ") || undefined;
const items = (values: string[] = []): PickItem[] => values.map((v) => ({ id: v, name: v }));
const sourceOf = (values?: string[]): PickSource => ({ word: ["value", "values"], placeholder: "Search", items: items(values) });

function TextValue({ param: p, value, onChange, used, error }: FieldOf) {
  const text = String(value ?? "");
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-1">
      <TextField
        label={nameOf(p)}
        required={p.required}
        help={helpOf(p, p.pattern_help)}
        missing="This value is needed."
        value={text}
        error={error}
        onChange={onChange}
        check={(v) => (fits(p.pattern, v) ? "" : `“${v.slice(0, 60)}” does not have the right form.${p.pattern_help ? "" : ` It has to fit ${p.pattern}.`}`)}
      />
      {text === "" && used.length > 0 && (
        <div className="flex flex-wrap items-center gap-x-3 text-xs">
          <span className="text-muted-foreground">Used before:</span>
          {used.slice(0, 3).map((v) => <Button key={String(v)} type="button" variant="link" className="max-w-full px-0" onClick={() => onChange(String(v))}><bdi className="truncate">{String(v)}</bdi></Button>)}
        </div>
      )}
    </div>
  );
}

const NONE = "\u0000";

function OneOf({ param: p, value, onChange, error }: FieldOf) {
  const field = { label: nameOf(p), required: p.required, help: helpOf(p), error };
  const chosen = typeof value === "string" && value !== "" ? value : null;
  const source = useMemo(() => sourceOf(p.values), [p.values]);
  if ((p.values?.length ?? 0) > LISTED) return <PickOneField {...field} source={source} known={chosen ? items([chosen]) : []} value={chosen} onChange={(v) => onChange(v ?? undefined)} />;
  const none = p.required ? [] : [{ value: NONE, label: "No choice" }];
  return <ListField {...field} value={chosen} onChange={(v) => onChange(v === NONE ? undefined : v)} options={[...none, ...items(p.values).map((v) => ({ value: v.id, label: v.name }))]} />;
}

function SomeOf({ param: p, value, onChange, error }: FieldOf) {
  const field = { label: nameOf(p), required: p.required, help: helpOf(p), error };
  const chosen = Array.isArray(value) ? value.map(String) : [];
  const source = useMemo(() => sourceOf(p.values), [p.values]);
  if ((p.values?.length ?? 0) > 8) return <PickManyField {...field} source={source} known={items(chosen)} value={chosen} onChange={onChange} />;
  return <ChecksField {...field} value={chosen} onChange={onChange} options={items(p.values).map((v) => ({ value: v.id, label: v.name }))} />;
}

function ConnectionValue({ param: p, value, onChange, automation, error }: FieldOf) {
  const { data, isPending, isError, refetch } = useConnectionChoices(automation);
  const source = useMemo((): PickSource => ({
    word: ["connection", "connections"],
    placeholder: "Search connections",
    items: (data?.data ?? []).map((c) => ({ id: c.name, name: c.name, detail: [c.kind, c.description].filter(Boolean).join(". "), icon: Plug })),
    loading: isPending,
    failed: isError,
    onRetry: () => void refetch(),
    whenEmpty: data?.note || "No connection to choose. An administrator can give access to one.",
  }), [data, isPending, isError, refetch]);
  const chosen = typeof value === "string" && value !== "" ? value : null;
  return <PickOneField label={nameOf(p)} required={p.required} help={helpOf(p)} missing="Choose a connection." error={error} source={source} known={chosen ? [{ id: chosen, name: chosen, icon: Plug }] : []} value={chosen} onChange={(v) => onChange(v ?? undefined)} />;
}

function NumberValue({ param: p, value, onChange, error }: FieldOf) {
  const bound = (v: Param["min"]) => (v === undefined ? undefined : Number(v));
  const help = helpOf(p, sayAllowed(p.min, p.max, (v) => showNumber(Number(v))));
  return <NumberField label={nameOf(p)} required={p.required} help={help} error={error} min={bound(p.min)} max={bound(p.max)} decimals={p.type === "float"} value={typeof value === "number" ? value : null} onChange={(n) => onChange(n ?? undefined)} />;
}

const YesNo = ({ param: p, value, onChange, error }: FieldOf) => (
  <SegmentField label={nameOf(p)} required={p.required} help={p.description} error={error} value={value === true ? "yes" : "no"} onChange={(v) => onChange(v === "yes")} options={[{ value: "yes", label: "Yes" }, { value: "no", label: "No" }]} />
);

const Several = (field: FieldOf) => (field.param.items === "enum" ? <SomeOf {...field} /> : <ListOfValues {...field} value={Array.isArray(field.value) ? field.value : []} />);

const FIELDS: Record<string, (field: FieldOf) => React.ReactNode> = {
  int: NumberValue,
  float: NumberValue,
  bool: YesNo,
  date: DayField,
  date_range: RangeField,
  enum: OneOf,
  connection: ConnectionValue,
  list: Several,
};

const FOLDS_FROM = 15;

interface Props {
  automation: string;
  params: Param[] | undefined;
  values: Values;
  onChange: (values: Values) => void;
  /** The days in it may move with each run. */
  scheduled?: boolean;
  /** What the server said of a value, by its name. */
  errors?: Record<string, string>;
}

const groupsOf = (questions: Param[]) => [...new Set(questions.map((p) => p.group ?? ""))].sort((a, b) => Number(a !== "") - Number(b !== ""));

function GroupHead({ group, own, folds, open, onOpen }: { group: string; own: Param[]; folds: boolean; open: boolean; onOpen: () => void }) {
  const needed = own.filter((p) => !isUsual(p)).length;
  return (
    <div className="grid gap-0.5">
      <div className="flex flex-wrap items-center gap-x-3">
        <h3 className="text-base font-semibold">{group}</h3>
        {folds && <Button type="button" variant="link" className="px-0" aria-expanded={open} onClick={onOpen}>{open ? "Hide" : `Show ${plural(own.length, "value")}`}</Button>}
        {needed > 0 && <span className="text-xs text-muted-foreground">{needed === 1 ? "1 value is" : `${needed} values are`} needed</span>}
      </div>
      {!open && <p className="text-xs text-muted-foreground">All have their usual values.</p>}
    </div>
  );
}

/** A field for each value that an automation asks for, in the groups of who wrote it. */
export function ValueFields({ automation, params, values, onChange, scheduled = false, errors = {} }: Props) {
  const used = useUsedValues(automation).data?.values ?? {};
  const [opened, setOpened] = useState<Set<string>>(new Set());
  const questions = asked(params);
  const flip = (group: string) => setOpened(new Set(opened.has(group) ? [...opened].filter((g) => g !== group) : [...opened, group]));
  return groupsOf(questions).map((group) => {
    const own = questions.filter((p) => (p.group ?? "") === group);
    const folds = group !== "" && questions.length >= FOLDS_FROM && own.every(isUsual) && !own.some((p) => errors[p.name]);
    const open = !folds || opened.has(group);
    return (
      <div key={group} className="grid grid-cols-[minmax(0,1fr)] gap-5">
        {group !== "" && <GroupHead group={group} own={own} folds={folds} open={open} onOpen={() => flip(group)} />}
        {open && own.map((p) => {
          const One = FIELDS[p.type] ?? TextValue;
          return <One key={p.name} automation={automation} param={p} value={values[p.name]} used={used[p.name] ?? []} error={errors[p.name]} scheduled={scheduled} onChange={(v) => onChange({ ...values, [p.name]: v })} />;
        })}
      </div>
    );
  });
}
