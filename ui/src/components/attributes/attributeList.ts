import type { FilterChoice, ListFilter } from "@/components/ui/list-filters";
import type { ListColumn } from "@/components/ui/list-columns";
import type { AttributeGroupView, AttributeView } from "@/api/portal/hooks/attributes";
import type { ListedAttribute } from "@/api/portal/hooks/projectList";
import { sayNumber, sayDate } from "@/lib/values";
import { minutesOf, sayMinutes } from "./duration";

// The attributes of a list: its columns, and what a filter by one says. In the
// address each is `f.a:<group>.<attribute>`, a value or two ends.

export const NOT_FILLED_IN = "Not set";
export const MAX_ATTRIBUTES = 10;

const NUMBERS = ["whole_number", "number", "money", "duration"];
const SIGNS: Record<string, string> = { USD: "$", EUR: "€", GBP: "£" };

const day = (iso: string) => sayDate(new Date(`${iso}T12:00:00`));

/** One value as a list shows it: a day as a day, an amount with its sign. */
export function sayValue(a: Pick<ListedAttribute, "type" | "unit">, text: string, currency?: string): string {
  if (a.type === "date") return /^\d{4}-\d{2}-\d{2}$/.test(text) ? day(text) : text;
  if (a.type === "money") return sayMoney(text, currency);
  if (a.type === "duration") return sayLength(text);
  if (NUMBERS.includes(a.type)) {
    const n = Number(text.replace(/[^\d.-]/g, ""));
    return `${Number.isNaN(n) ? text : sayNumber(n)}${a.unit ? ` ${a.unit}` : ""}`;
  }
  return text;
}

function sayLength(text: string): string {
  const minutes = minutesOf(text);
  return minutes === null ? text : sayMinutes(minutes);
}

function sayMoney(text: string, currency?: string): string {
  const [, amount = text, of = currency ?? "USD"] = /^([\d.,-]+)\s*([A-Z]{3})?$/.exec(text) ?? [];
  const n = Number(amount.replace(/,/g, ""));
  const said = Number.isNaN(n) ? amount : sayNumber(n);
  return SIGNS[of] ? `${SIGNS[of]}${said}` : `${said} ${of}`;
}

export interface Ends {
  from: string;
  to: string;
  /** Only amounts in this currency. */
  currency?: string;
}

/** Reads "100..200", and "100..200..EUR" for amounts in one currency. */
export function readEnds(value: string | undefined): Ends | null {
  const [from, to, currency, ...rest] = (value ?? "").split("..");
  if (from === undefined || to === undefined || rest.length > 0 || (from === "" && to === "")) return null;
  return { from, to, currency };
}

/** The server does not turn two ends that stand the wrong way round. */
export function writeEnds(a: ListedAttribute, ends: Ends): string[] {
  const [from, to] = isTurned(a, ends) ? [ends.to, ends.from] : [ends.from, ends.to];
  return from || to ? [[from, to, ...(ends.currency ? [ends.currency] : [])].join("..")] : [];
}

const amountOf = (a: ListedAttribute, end: string) => (a.type === "duration" ? (minutesOf(end) ?? NaN) : Number(end));

/** Whether the first end is after the second. They are then read the other way round. */
export const isTurned = (a: ListedAttribute, { from, to }: Ends) => from !== "" && to !== "" && (a.type === "date" ? from > to : amountOf(a, from) > amountOf(a, to));

const sayBetween = (words: [string, string], a: string, b: string) => {
  if (a && b) return a === b ? a : `${a} to ${b}`;
  return a ? words[0].replace("%", a) : words[1].replace("%", b);
};

/** "10 or more", "from January 1", "$20,000 to $100,000" */
export function sayEnds(a: ListedAttribute, ends: Ends): string {
  const { from, to } = ends;
  const said = (v: string) => (v ? sayValue(a, v, ends.currency) : "");
  return sayBetween(a.type === "date" ? ["from %", "until %"] : ["% or more", "up to %"], said(from), said(to));
}

/** What one chosen value is called. */
export function sayChosen(a: ListedAttribute, value: string, labels: FilterChoice[] = []): string {
  if (value === "") return NOT_FILLED_IN;
  const ends = readEnds(value);
  if (ends && a.range) return sayEnds(a, ends);
  return labels.find((o) => o.value === value)?.label ?? sayValue(a, value);
}

/** The filters by attribute, for the marks over the list. Their control is the page's own. */
export const attributeFilters = (attributes: ListedAttribute[], chosen: Record<string, string[]>, choices: (filter: string) => FilterChoice[]): ListFilter[] =>
  attributes.map((a) => ({
    id: a.name,
    label: a.label,
    elsewhere: true,
    options: (chosen[a.name] ?? []).map((value) => ({ value, label: sayChosen(a, value, choices(a.name)) })),
  }));

const viewOf = (groups: AttributeGroupView[] | undefined, name: string): AttributeView | undefined => {
  const [group = "", key = ""] = name.slice(2).split(".");
  return groups?.find((g) => g.key === group)?.attributes.find((a) => a.key === key);
};

/** What a row says for an attribute. */
export function heldText(groups: AttributeGroupView[] | undefined, a: ListedAttribute): string {
  const held = viewOf(groups, a.name);
  return (held?.values ?? []).map((v) => (v.hidden ? "No access" : sayValue({ type: a.type, unit: undefined }, v.text ?? ""))).join(", ");
}

const orderOf = (a: ListedAttribute) => (a.type === "date" ? "time" : NUMBERS.includes(a.type) ? "amount" : "text") as "time" | "amount" | "text";

/** A column for each attribute. Those an administrator did not choose for lists wait in "Columns and sort". */
export const attributeColumns = <R extends { attributes?: AttributeGroupView[] }>(attributes: ListedAttribute[]): ListColumn<R>[] =>
  attributes.map((a) => ({
    id: a.name,
    label: a.label,
    text: (row) => heldText(row.attributes, a) || "None",
    width: 110,
    order: orderOf(a),
    number: NUMBERS.includes(a.type),
    hidden: !a.show_in_lists,
  }));

/** "client.key_region" as words, for an attribute that no row tells the label of. */
export const plainName = (id: string) => {
  const name = id.split(".").pop()!.replace(/[-_]/g, " ");
  return name.charAt(0).toUpperCase() + name.slice(1);
};
