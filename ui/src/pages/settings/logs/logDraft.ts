import type { Connectable, LogFieldInput, LogInput } from "@/api/admin/hooks/logs";
import type { AttributeDefinition, AttributeType } from "@/api/portal/hooks/attributes";
import type { Log } from "@/api/portal/hooks/logs";
import { plural } from "@/lib/values";
import { inputOf as attributeInput, isNumber, type Draft } from "../attributeGroups/attributeDraft";
import { draftsOf, newOption, sayLosses } from "../attributeGroups/optionDrafts";
import { TYPES } from "../attributeGroups/words";

// A log while an administrator sets it up (#3712).

/** A field: an attribute with one value. */
export interface FieldDraft extends Draft {
  id: string;
  /** Left out until it is saved. */
  key?: string;
  /** How many entries hold it. */
  uses: number;
}

export interface LogDraft extends Pick<Log, "label" | "description" | "on" | "every_project" | "others"> {
  fields: FieldDraft[];
  /** The field and the attribute that are compared (#3713), or null. */
  budget: { field: string; attribute: string } | null;
  /** The percentages of it at which people are told (#3738). */
  tell: number[];
}

/** Those an administrator chooses from, and the ones a new budget starts with. */
export const PERCENTAGES = [50, 75, 80, 90, 100];
const TOLD_AT_FIRST = [80, 100];

/** The types a field can have: the ones that add up first. */
const OFFERED: AttributeType[] = ["duration", "number", "whole_number", "money", "choice", "yes_no", "text", "person", "link"];
export const fieldTypes = (now: AttributeType) => [...OFFERED, ...(OFFERED.includes(now) ? [] : [now])].map((t) => TYPES.find((x) => x.value === t)!);

const SUMS: AttributeType[] = OFFERED.slice(0, 4);
export const addsUp = (type: AttributeType) => SUMS.includes(type);

let made = 0;
export const newField = (): FieldDraft => ({
  id: `new-${++made}`, uses: 0, label: "", help: "", type: "text", visibility: "readers", multiple: false, required: false, unit: "", currency: "", show_in_lists: false, retired: false, options: [newOption(), newOption()],
});

function fieldDraft(a: AttributeDefinition): FieldDraft {
  const { key, label, help = "", type, visibility, required = false, unit = "", currency = "", retired = false, uses = 0 } = a;
  return { ...newField(), id: key, key, uses, label, help, type, visibility, required, unit, currency, retired, options: type === "choice" ? draftsOf(a.options) : [newOption(), newOption()] };
}

export function draftOf(log?: Log): LogDraft {
  if (!log) return { label: "", description: "", on: ["work_item"], every_project: true, others: "leads", fields: [newField()], budget: null, tell: TOLD_AT_FIRST };
  const { label, description, on, every_project, others, budget, fields } = log;
  return { label, description, on, every_project, others, fields: fields.map(fieldDraft), budget: budget && { field: budget.field, attribute: budget.attribute }, tell: budget?.tell ?? TOLD_AT_FIRST };
}

export const inUse = (d: LogDraft) => d.fields.filter((f) => !f.retired);

function fieldInput({ id: _id, uses: _uses, key, ...f }: FieldDraft): LogFieldInput {
  return { ...attributeInput(f), ...(key && { key }) };
}

/** What is saved. A new field that a budget names has no key yet, so its name stands for it. */
export function inputOf(d: LogDraft, connectable: Connectable[]): LogInput {
  const field = d.budget && inUse(d).find((f) => f.id === d.budget!.field);
  const of = d.budget && connectable.find((c) => c.attribute === d.budget!.attribute);
  return {
    label: d.label.trim(), description: d.description.trim(), on: d.on, every_project: d.every_project, others: d.others,
    fields: d.fields.map(fieldInput), budget: field && d.budget ? { field: field.key ?? field.label.trim(), attribute: d.budget.attribute, label: of?.label ?? "", tell: d.tell } : null,
  };
}

const kindOf = (type: AttributeType) => (isNumber(type) ? "number" : type);

export interface BudgetChoice {
  value: string;
  label: string;
  field: string;
  attribute: string;
}

/** Every field that adds up with every attribute of its type. */
export const budgetChoices = (d: LogDraft, connectable: Connectable[]): BudgetChoice[] =>
  inUse(d).filter((f) => addsUp(f.type)).flatMap((f) =>
    connectable.filter((c) => kindOf(c.type) === kindOf(f.type)).map((c) => ({ value: `${f.id} ${c.attribute}`, label: `${f.label.trim() || "This field"} compared with “${c.label}” in ${c.group}`, field: f.id, attribute: c.attribute })));

/** Why there is nothing to compare, or "". */
export function whyNoBudget(d: LogDraft, choices: BudgetChoice[]): string {
  if (!inUse(d).some((f) => addsUp(f.type))) return "Needs a field that adds up.";
  return choices.length === 0 ? "No attribute of projects, epics or work items has the same type. Add one in Attributes." : "";
}

/** What is wrong with a field's name, or "". */
export function nameProblem(d: LogDraft, f: FieldDraft): string {
  const name = f.label.trim().toLowerCase();
  if (!name) return "Enter a name.";
  if (!/[\p{L}\p{N}]/u.test(name)) return "Enter a name with at least one letter or number.";
  return inUse(d).some((o) => o.id !== f.id && o.label.trim().toLowerCase() === name) ? "Another field has this name." : "";
}

const entries = (n: number) => plural(n, "entry", "entries");

/** What a save does to entries that are there, one sentence each. */
export function lossesOf(d: LogDraft, saved?: Log): string[] {
  return (saved?.fields ?? []).flatMap((was) => {
    const now = d.fields.find((f) => f.key === was.key);
    if (now?.retired && !was.retired) return [`${entries(now.uses)} ${now.uses === 1 ? "keeps" : "keep"} “${was.label}”. It can no longer be filled in.`];
    return now?.type === "choice" && was.type === "choice" ? sayLosses(now.options, was.options ?? [], entries) : [];
  });
}

/** A field as the entry form draws it before it is saved. */
export const previewOf = (f: FieldDraft): AttributeDefinition => ({
  id: f.id, key: f.id, label: f.label.trim() || "Field", help: f.help, type: f.type, visibility: f.visibility, required: f.required, unit: isNumber(f.type) ? f.unit : "", currency: f.type === "money" ? f.currency : "",
  options: f.options.filter((o) => o.label.trim() && !o.retired && !o.into).map((o) => ({ key: o.id, label: o.label.trim(), aliases: [] })),
});
