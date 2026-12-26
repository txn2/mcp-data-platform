import type { ScriptParam } from "@/api/admin/hooks/connectionHandlers";
import { ListField } from "@/components/ui/choice-field";
import { DateField } from "@/components/ui/date-field";
import { NumberField } from "@/components/ui/quantity-field";
import { TextField } from "@/components/ui/text-field";
import { isList, readList } from "./draft";

const NOT_GIVEN = "-";
const WHOLE = new Set(["int", "integer"]);
const NUMBERS = new Set(["int", "integer", "float", "number"]);
const YES_NO = [{ value: "true", label: "Yes" }, { value: "false", label: "No" }];
const YES = new Set(["bool", "boolean"]);

const asNumber = (value: unknown): number | undefined => (typeof value === "number" ? value : undefined);
const asText = (value: unknown): string => (typeof value === "string" ? value : value === undefined ? "" : JSON.stringify(value));

function choicesOf(p: ScriptParam) {
  if (YES.has(p.type)) return YES_NO;
  return p.values?.length ? p.values.map((value) => ({ value, label: value })) : undefined;
}

interface Shared { label: string; help?: string; required: boolean }
interface OneValue { param: ScriptParam; field: Shared; value: string; onChange: (value: string) => void }

function sharedOf(p: ScriptParam): Shared {
  const usual = asText(p.default);
  return { label: p.label || p.name, help: [p.description, usual && `Without a value it is ${usual}.`].filter(Boolean).join(" ") || undefined, required: p.required && p.default === undefined };
}

function ChoiceValue({ field, choices, value, onChange }: OneValue & { choices: { value: string; label: string }[] }) {
  if (field.required) return <ListField {...field} value={value || null} onChange={onChange} options={choices} />;
  return <ListField {...field} value={value || NOT_GIVEN} onChange={(v) => onChange(v === NOT_GIVEN ? "" : v)} options={[{ value: NOT_GIVEN, label: "Not given" }, ...choices]} />;
}

const NumberValue = ({ param: p, field, value, onChange }: OneValue) =>
  <NumberField {...field} decimals={!WHOLE.has(p.type)} min={asNumber(p.min) ?? -Infinity} max={asNumber(p.max)} value={value === "" ? null : Number(value)} onChange={(n) => onChange(n === null ? "" : String(n))} />;

const ListValue = ({ field, value, onChange }: OneValue) =>
  <TextField {...field} help={`${field.help ?? ""} Separate several with a comma.`.trim()} value={value} onChange={onChange} check={(v) => (readList(v) ? "" : "This list is not complete. Look for a missing bracket or quotation mark.")} />;

function ValueField(props: Omit<OneValue, "field">) {
  const { param: p, value, onChange } = props;
  const one = { ...props, field: sharedOf(p) };
  const choices = choicesOf(p);
  if (choices) return <ChoiceValue {...one} choices={choices} />;
  if (NUMBERS.has(p.type)) return <NumberValue {...one} />;
  if (p.type === "date") return <DateField {...one.field} value={value} onChange={onChange} />;
  return isList(p.type) ? <ListValue {...one} /> : <TextField {...one.field} value={value} onChange={onChange} />;
}

/** The values that the code of the automation asks for. */
export function ValueFields({ params, values, onChange }: { params: ScriptParam[]; values: Record<string, string>; onChange: (values: Record<string, string>) => void }) {
  // A value that is taken from the caller is not asked for.
  return params.filter((p) => !p.bind).map((p) => <ValueField key={p.name} param={p} value={values[p.name] ?? ""} onChange={(value) => onChange({ ...values, [p.name]: value })} />);
}
