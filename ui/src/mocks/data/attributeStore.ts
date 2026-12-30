import type {
  AttributeCard,
  AttributeDefinition,
  AttributeGroup,
  AttributeGroupView,
  AttributeKind,
  AttributeOption,
  AttributeReason,
  AttributeSwitch,
  AttributeType,
  AttributeValue,
  AttributeView,
  ItemAttributeChange,
  Money,
  RowAttribute,
} from "@/api/portal/hooks/attributes";
import { minutesOf, sayMinutes } from "@/components/attributes/duration";
import { ME, roleOf, store } from "./projectStore";
import { ago, findEpic, findItem } from "./workStore";

// The attribute groups an Acme deployment defines and what its work holds
// (#3156, #3157), mirroring internal/attribute. Module state, so a write
// within one mock session is what the pages read back. The mock caller
// manages every item but the ones in READ_ONLY, which show what a reader
// sees: no managers-only attribute and nothing to change.

const NOW = "2026-12-18T15:00:00Z";

const READ_ONLY = new Set(["asset:ast_research", "prompt:brand-voice", "asset:ast-009"]);

const attribute = (key: string, label: string, type: AttributeType, more: Partial<AttributeDefinition> = {}): AttributeDefinition => ({
  id: `atr_${key.replace(/-/g, "")}`,
  key,
  label,
  type,
  visibility: "readers",
  ...more,
});

const option = (key: string, label: string, aliases: string[] = [], retired = false): AttributeOption => ({ id: `opt_${key}`, key, label, aliases, ...(retired ? { retired } : {}) });

export const groups: AttributeGroup[] = [
  {
    id: "agr_client",
    key: "client-project",
    label: "Client project",
    description: "Work done for a client, and who to call about it.",
    visibility: "readers",
    kinds: ["project"],
    on_every_project: true,
    attributes: [
      attribute("billing-code", "Billing code", "text", { required: true, show_in_lists: true, help: "The code time on this project is billed to." }),
      attribute("client-contact", "Client contact", "person"),
      attribute("email", "Email", "email", { multiple: true }),
      attribute("phone", "Phone numbers", "phone", { multiple: true }),
      attribute("engaged", "Initial engagement date", "date", { show_in_lists: true, required: true }),
      attribute("service-level", "Service level", "choice", {
        show_in_lists: true,
        options: [option("standard", "Standard", ["Basic"]), option("priority", "Priority"), option("retainer", "Retainer", ["Monthly"]), option("gold", "Gold", [], true)],
      }),
      attribute("rate", "Rate", "money", { visibility: "managers", currency: "USD" }),
    ],
  },
  {
    id: "agr_details",
    key: "project-details",
    label: "Project details",
    description: "",
    visibility: "readers",
    kinds: ["project"],
    on_every_project: false,
    attributes: [
      attribute("phase", "Phase", "choice", { options: [option("discovery", "Discovery"), option("build", "Build"), option("launch", "Launch")] }),
      attribute("warehouse", "Warehouse", "connection"),
    ],
  },
  {
    id: "agr_deliverable",
    key: "client-deliverable",
    label: "Client deliverable",
    description: "A piece of work handed to a client.",
    visibility: "readers",
    kinds: ["site", "application", "asset", "resource", "resource_folder"],
    on_every_project: false,
    attributes: [
      attribute("billing-code", "Billing code", "text", { show_in_lists: true }),
      attribute("delivered", "Delivered on", "date", { show_in_lists: true }),
      attribute("approved-by", "Approved by", "person"),
      attribute("margin", "Margin", "number", { visibility: "managers", unit: "%" }),
    ],
  },
  {
    id: "agr_review",
    key: "review",
    label: "Review",
    description: "Who looks at it again, and when.",
    visibility: "readers",
    kinds: ["automation", "collection", "knowledge_page", "prompt", "connection", "webhook_source"],
    on_every_project: false,
    attributes: [
      attribute("review-on", "Review on", "date", { show_in_lists: true }),
      attribute("reviewed", "Reviewed", "yes_no"),
      attribute("hours", "Hours to review", "whole_number", { unit: "h" }),
      attribute("runbook", "Runbook", "link"),
      attribute("notes", "Notes", "long_text"),
    ],
  },
  {
    id: "agr_planning",
    key: "planning",
    label: "Planning",
    description: "What comes first, and who does it.",
    visibility: "readers",
    kinds: ["work_item"],
    on_every_project: false,
    attributes: [
      attribute("priority", "Priority", "choice", { show_in_lists: true, options: [option("high", "High", ["Urgent"]), option("medium", "Medium"), option("low", "Low")] }),
      attribute("department", "Department", "choice", { show_in_lists: true, options: [option("web", "Web"), option("stores", "Stores")] }),
      attribute("agreed-price", "Agreed price", "money", { visibility: "managers", currency: "USD" }),
    ],
  },
  {
    id: "agr_estimate",
    key: "estimate",
    label: "Estimate",
    description: "",
    visibility: "readers",
    kinds: ["work_item"],
    on_every_project: false,
    on_every_work_item: true,
    attributes: [attribute("time-estimate", "Time estimate", "duration")],
  },
  {
    id: "agr_billing",
    key: "billing",
    label: "Billing",
    description: "",
    visibility: "readers",
    kinds: ["epic"],
    on_every_project: false,
    attributes: [attribute("cost-center", "Cost center", "text", { show_in_lists: true })],
  },
];

interface Held {
  groups: string[];
  /** The values held, by group and attribute. */
  values: Record<string, AttributeValue[]>;
}

const held = new Map<string, Held>();
let nextValue = 1;

const BY_ID: AttributeType[] = ["email", "phone", "person", "link"];

export const refOf = (group: string, key: string) => `${group}.${key}`;

export function definition(ref: string): { group: AttributeGroup; attribute: AttributeDefinition } | undefined {
  const dot = ref.indexOf(".");
  const group = groups.find((g) => g.key === ref.slice(0, dot));
  const found = group?.attributes.find((a) => a.key === ref.slice(dot + 1));
  return group && found ? { group, attribute: found } : undefined;
}

/** textOf is a value as the server writes it out. */
function textOf(a: AttributeDefinition, v: unknown): string {
  if (a.type === "choice") return a.options?.find((o) => o.key === v)?.label ?? String(v);
  if (a.type === "yes_no") return v ? "Yes" : "No";
  if (a.type === "duration") return sayMinutes(minutesOf(String(v)) ?? 0);
  if (a.type === "money") return `${Number((v as Money).amount).toFixed(2)} ${(v as Money).currency}`;
  return a.unit && a.type !== "text" ? `${String(v)} ${a.unit}` : String(v);
}

/** meant is the option a spelling names, as the server reads one. */
function meant(a: AttributeDefinition, v: unknown): AttributeOption | undefined {
  const said = String(v).trim().toLowerCase();
  return a.options?.find((o) => [o.key, o.label, ...o.aliases].some((s) => s.toLowerCase() === said));
}

const refused = (a: AttributeDefinition, says: string) => `${a.label}: ${says}`;

/** shapes is what each type refuses. */
const SHAPES: Partial<Record<AttributeType, { ok: (v: unknown) => boolean; says: string }>> = {
  email: { ok: (v) => /^[^@\s]+@[^@\s]+\.[^@\s]+$/.test(String(v)), says: "write one address, as name@example.com" },
  phone: { ok: (v) => /^\+[\d ()-]{7,}$/.test(String(v)), says: "start with + and the country code" },
  link: { ok: (v) => /^https?:\/\//.test(String(v)), says: "write the whole address, starting with https://" },
  date: { ok: (v) => /^\d{4}-\d{2}-\d{2}$/.test(String(v)), says: "write the date as YYYY-MM-DD" },
  whole_number: { ok: (v) => Number.isInteger(Number(v)), says: "write a whole number" },
  number: { ok: (v) => Number.isFinite(Number(v)), says: "write a number" },
  duration: { ok: (v) => minutesOf(String(v)) !== null, says: "write 2h for hours or 2m for minutes" },
};

/** stored is one value as it is kept, or why it is refused. */
function stored(a: AttributeDefinition, sent: unknown): AttributeValue | string {
  const entry = typeof sent === "object" && sent !== null && "value" in sent ? (sent as { value: unknown; label?: string }) : { value: sent };
  const opt = a.type === "choice" ? meant(a, entry.value) : undefined;
  if (a.type === "choice" && !opt) return refused(a, `choose ${(a.options ?? []).filter((o) => !o.retired).map((o) => o.label).join(", ")}`);
  const shape = SHAPES[a.type];
  if (shape && !shape.ok(entry.value)) return refused(a, shape.says);
  const value = (opt?.key ?? entry.value) as AttributeValue["value"];
  return {
    id: `atv_${nextValue++}`,
    value,
    text: textOf(a, value),
    ...(entry.label ? { label: entry.label } : {}),
    ...(opt?.retired ? { retired: true } : {}),
    ...(BY_ID.includes(a.type) || a.visibility === "managers" ? { by_id: true } : {}),
  };
}

const keyOf = (kind: string, id: string) => `${kind}:${id}`;

type WorkKind = AttributeSwitch["kind"];
const isWork = (kind: string): kind is WorkKind => kind === "epic" || kind === "work_item";
const workOf = (kind: string, id: string) => (kind === "epic" ? findEpic(undefined, id) : findItem(undefined, id));
const everywhere = (g: AttributeGroup, kind: WorkKind) => Boolean(kind === "epic" ? g.on_every_epic : g.on_every_work_item);

/** What Leads chose for the work of their projects: "prj_web:work_item:planning". */
const chosen = new Map<string, boolean>();
function isOn(g: AttributeGroup, kind: WorkKind, project: string): boolean {
  const own = chosen.get(`${project}:${kind}:${g.key}`);
  const above = store.get(project)?.summary.parent_id;
  return everywhere(g, kind) || (own ?? (above ? isOn(g, kind, above) : false));
}

/** The groups that the epics and the work items of a project can carry. */
export function switchesOf(project: string): AttributeSwitch[] {
  const leads = leadsIt(project);
  return (["work_item", "epic"] as const).flatMap((kind) => groups.filter((g) => g.kinds.includes(kind)).map((g) => ({
    group: g.key, label: g.label, description: g.description, kind,
    attributes: g.attributes.filter((a) => !a.retired && readable(a, leads)).map(({ key, label }) => ({ key, label })),
    on: isOn(g, kind, project), everywhere: everywhere(g, kind),
  })));
}

/** Turns a group on or off for the work of a project, or says why not. */
export function turnGroup(project: string, key: string, kind: WorkKind, on: boolean): string | undefined {
  const g = groups.find((x) => x.key === key && x.kinds.includes(kind));
  if (!g) return "no such attribute group";
  if (everywhere(g, kind)) return `${g.label} is on every project`;
  chosen.set(`${project}:${kind}:${key}`, on);
  return undefined;
}

/** The groups an item has: an epic and a work item have those that are on in their project. */
const groupsOn = (kind: string, id: string, item?: Held): string[] => {
  if (!isWork(kind)) return item?.groups ?? [];
  const project = workOf(kind, id)?.project ?? "";
  return groups.filter((g) => g.kinds.includes(kind) && isOn(g, kind, project)).map((g) => g.key);
};

/** What lists show of an epic or a work item. */
export const shownOf = (kind: WorkKind, id: string): RowAttribute[] =>
  groupViews(kind, id).flatMap((g) => g.attributes.filter((a) => a.show_in_lists && a.values.length > 0).map((a) => ({ filter: `attr.${g.key}.${a.key}`, label: a.label, values: a.values.map((v) => v.text ?? "") })));

function itemOf(kind: string, id: string): Held {
  const at = keyOf(kind, id);
  const now = held.get(at) ?? { groups: groups.filter((g) => kind === "project" && g.on_every_project).map((g) => g.key), values: {} };
  held.set(at, now);
  return now;
}

/** A Viewer reads the attributes of a project. */
const readsOnly = (project: string) => {
  const s = store.get(project);
  return s !== undefined && roleOf(s) === "viewer";
};
function leadsIt(project: string): boolean {
  const s = store.get(project);
  return s !== undefined && roleOf(s) === "lead";
}
const manages = (kind: string, id: string) => (isWork(kind) ? leadsIt(workOf(kind, id)?.project ?? "") : !READ_ONLY.has(keyOf(kind, id)) && !(kind === "project" && readsOnly(id)));
const writes = (kind: string, id: string) => (isWork(kind) ? !readsOnly(workOf(kind, id)?.project ?? "") : manages(kind, id));
const readable = (a: AttributeDefinition, manager: boolean) => manager || a.visibility === "readers";

function viewOf(g: AttributeGroup, a: AttributeDefinition, values: AttributeValue[]): AttributeView {
  const { id: _id, options, retired: _retired, uses: _uses, ...rest } = a;
  return {
    ...rest,
    visibility: g.visibility === "managers" ? "managers" : a.visibility,
    ...(options ? { options: options.filter((o) => !o.retired).map(({ key, label }) => ({ key, label })) } : {}),
    ...(a.required && values.length === 0 ? { missing: true } : {}),
    values,
    ...(values.length > 0 ? { set_by: "dana@example.com", set_at: NOW } : {}),
  };
}

/** groupViews is what an item holds, as the mock caller sees it. */
export function groupViews(kind: string, id: string): AttributeGroupView[] {
  const item = held.get(keyOf(kind, id)) ?? (kind === "project" ? itemOf(kind, id) : undefined);
  const manager = manages(kind, id);
  const on = groupsOn(kind, id, item);
  return groups
    .filter((g) => on.includes(g.key) && g.kinds.includes(kind as AttributeKind))
    .map((g) => {
      const attributes = g.attributes
        .filter((a) => readable(a, manager))
        .map((a) => viewOf(g, a, item?.values[refOf(g.key, a.key)] ?? []))
        .filter((a) => a.values.length > 0 || (writes(kind, id) && !definition(refOf(g.key, a.key))?.attribute.retired));
      return {
        key: g.key,
        label: g.label,
        ...(g.description ? { description: g.description } : {}),
        ...(g.on_every_project ? { on_every_project: true } : {}),
        held: attributes.reduce((n, a) => n + a.values.length, 0),
        attributes,
      };
    });
}

export function cardOf(kind: string, id: string): AttributeCard {
  const manager = manages(kind, id);
  const views = groupViews(kind, id);
  const addable = manager && !isWork(kind) ? groups.filter((g) => g.kinds.includes(kind as AttributeKind) && !views.some((v) => v.key === g.key)) : [];
  return { groups: views, can_write: writes(kind, id), can_manage: manager, addable: addable.map(({ key, label, description }) => ({ key, label, description })), version: versionOf(kind, id) };
}

const versions = new Map<string, number>();
/** Counts the changes of one thing's values. */
export const versionOf = (kind: string, id: string) => String(versions.get(keyOf(kind, id)) ?? 1);

function setValue(item: Held, ref: string, sent: unknown): string | undefined {
  const found = definition(ref);
  if (!found) return `the item has no attribute "${ref}" that you can set`;
  if (sent === null) {
    delete item.values[ref];
    return undefined;
  }
  const made = (Array.isArray(sent) ? sent : [sent]).map((v) => stored(found.attribute, v));
  const bad = made.find((v) => typeof v === "string");
  if (typeof bad === "string") return bad;
  item.values[ref] = made as AttributeValue[];
  return undefined;
}

/** The attributes that a log is compared with, as "group.attribute". */
export const budgets = new Set<string>();

/** changeItem applies one change, answering what refused it. Nothing is kept of a refused one. */
export function changeItem(kind: string, id: string, change: ItemAttributeChange & { /** It is part of another change of the item. */ quiet?: boolean }): string | undefined {
  const now = itemOf(kind, id);
  const next: Held = { groups: [...now.groups], values: { ...now.values } };
  if (change.add_group) {
    const g = groups.find((x) => x.key === change.add_group);
    if (!g?.kinds.includes(kind as AttributeKind)) return `${g?.label ?? change.add_group} does not apply to this kind`;
    next.groups.push(g.key);
  }
  for (const [group, values] of Object.entries(change.attributes ?? {})) {
    if (!next.groups.includes(group)) next.groups.push(group);
    for (const [key, sent] of Object.entries(values)) {
      const said = setValue(next, refOf(group, key), sent);
      if (said) return said;
    }
  }
  if (change.remove_group) {
    const refs = Object.keys(next.values).filter((r) => r.startsWith(`${change.remove_group}.`));
    if (change.clear_values) for (const r of refs) delete next.values[r];
    next.groups = next.groups.filter((g) => g !== change.remove_group);
  }
  held.set(keyOf(kind, id), next);
  const x = isWork(kind) ? workOf(kind, id) : undefined;
  if (x && !change.quiet) {
    x.version += 1;
    const set = Object.entries(change.attributes ?? {}).flatMap(([g, values]) => Object.keys(values).map((a) => refOf(g, a)));
    const saidIn = (of: Held, ref: string) => (of.values[ref] ?? []).map((v) => v.text ?? "").join(", ");
    // Of a budget the history keeps the value before and after (#3713).
    const both = (ref: string) => budgets.has(ref) && { before: saidIn(now, ref), after: saidIn(next, ref) };
    x.history = [...x.history, ...set.map((ref) => ({ action: "attribute_changed", actor: ME, agent: false, from: "", to: definition(ref)?.attribute.label ?? ref, at: ago(0), ...both(ref) }))];
  }
  versions.set(keyOf(kind, id), Number(versionOf(kind, id)) + 1);
  return undefined;
}

/** usesOf is how many items hold a value for an attribute, or for one option of it. */
export function usesOf(ref: string, opt?: string): number {
  return [...held.values()].filter((h) => (h.values[ref] ?? []).some((v) => !opt || v.value === opt)).length;
}

/**
 * deleteGroup deletes a group nothing uses and says nothing, or says how many
 * items use it and leaves it (#3206).
 */
export function deleteGroup(g: AttributeGroup): string | undefined {
  const [has, keeps] = [new Map<AttributeKind, number>(), new Map<AttributeKind, number>()];
  for (const [at, h] of held) {
    const kind = at.slice(0, at.indexOf(":")) as AttributeKind;
    const holds = Object.entries(h.values).some(([r, v]) => r.startsWith(`${g.key}.`) && v.length > 0);
    const on = h.groups.includes(g.key) && !(g.on_every_project && kind === "project");
    if (on || holds) (on ? has : keeps).set(kind, ((on ? has : keeps).get(kind) ?? 0) + 1);
  }
  const words = (by: Map<AttributeKind, number>) => [...by].map(([k, n]) => `${n} ${k.replace("_", " ")}${n === 1 ? "" : "s"}`).join(" and ");
  const total = [...has.values(), ...keeps.values()].reduce((a, b) => a + b, 0);
  if (total === 0) {
    groups.splice(groups.indexOf(g), 1);
    return undefined;
  }
  const said = [has.size > 0 && `${words(has)} have the group`, keeps.size > 0 && `${words(keeps)} ${g.on_every_project ? "" : "it was removed from still "}hold a value`].filter(Boolean);
  return `${total} ${total === 1 ? "item uses" : "items use"} it: ${said.join(", and ")}. Clear them first, or retire its attributes to stop them being offered.`;
}

/** catalog is every group with how much of the work uses each part, as an administrator reads it. */
export function catalog(): AttributeGroup[] {
  return groups.map((g) => {
    const uses: Partial<Record<AttributeKind, number>> = {};
    for (const [at, h] of held) {
      const kind = at.slice(0, at.indexOf(":")) as AttributeKind;
      if (Object.keys(h.values).some((r) => r.startsWith(`${g.key}.`))) uses[kind] = (uses[kind] ?? 0) + 1;
    }
    return {
      ...g,
      uses,
      attributes: g.attributes.map((a) => {
        const ref = refOf(g.key, a.key);
        return { ...a, uses: usesOf(ref), ...(a.options ? { options: a.options.map((o) => ({ ...o, uses: usesOf(ref, o.key) })) } : {}) };
      }),
    };
  });
}

/** moveOption makes every item holding one option hold another, for a merge. */
export function moveOption(ref: string, from: string, into: AttributeOption) {
  for (const h of held.values()) {
    h.values[ref] = (h.values[ref] ?? []).map((v) => (v.value === from ? { ...v, value: into.key, text: into.label } : v));
    if (h.values[ref]!.length === 0) delete h.values[ref];
  }
}

const comparable = (v: AttributeValue) => (typeof v.value === "object" ? Number(v.value.amount) : typeof v.value === "number" ? v.value : String(v.value ?? ""));

/** TESTS is each way to match a value (attribute.Term). */
const TESTS: Record<string, (v: AttributeValue, want: string) => boolean> = {
  is: (v, want) => want.split("|").some((w) => [v.text, String(v.value)].some((s) => s?.toLowerCase() === w.toLowerCase())),
  contains: (v, want) => !!v.text?.toLowerCase().includes(want.toLowerCase()),
  id: (v, want) => v.text === valueText(want),
  before: (v, want) => comparable(v) < asNeeded(v, want),
  after: (v, want) => comparable(v) > asNeeded(v, want),
  between: (v, want) => {
    const [from = "", to = ""] = want.split("..");
    return comparable(v) >= asNeeded(v, from) && comparable(v) <= asNeeded(v, to);
  },
};

const asNeeded = (v: AttributeValue, want: string) => (typeof comparable(v) === "number" ? Number(want) : want);

/** Every value held of an attribute, with what holds it: "project:prj_1". */
export const heldValues = (ref: string) => [...held].flatMap(([at, h]) => (h.values[ref] ?? []).map((value) => ({ at, value })));

/** valueText is the text of a stored value, by its id. */
export function valueText(id: string): string | undefined {
  for (const h of held.values()) for (const list of Object.values(h.values)) for (const v of list) if (v.id === id) return v.text;
  return undefined;
}

/** valueID is the id a filter names a value by, "" when nothing holds it. */
export function valueID(ref: string, text: string): string {
  for (const h of held.values()) {
    const v = (h.values[ref] ?? []).find((x) => x.text?.toLowerCase() === text.trim().toLowerCase());
    if (v?.id) return v.id;
  }
  return "";
}

export interface Holding {
  kind: AttributeKind;
  id: string;
  reason: AttributeReason;
}

/** holding is the items that match one filter by what they hold themselves, or why it is refused. */
export function holding(term: string): Holding[] | string {
  const [ref = "", op = "", ...rest] = term.split(":");
  const found = definition(ref);
  if (!found) return `"${ref}" is not an attribute you can filter by; manage_project command=attributes lists them`;
  const want = rest.join(":");
  const reason = { attribute: ref, label: found.attribute.label };
  const out: Holding[] = [];
  for (const [at, h] of held) {
    const colon = at.indexOf(":");
    const item = { kind: at.slice(0, colon) as AttributeKind, id: at.slice(colon + 1) };
    const values = h.values[ref] ?? [];
    if (!isWork(item.kind) && op === "not_set") {
      if (values.length === 0 && h.groups.includes(found.group.key)) out.push({ ...item, reason });
      continue;
    }
    const v = op === "set" ? values[0] : values.find((x) => TESTS[op]?.(x, want));
    if (v) out.push({ ...item, reason: { ...reason, text: v.text } });
  }
  return out;
}

/** The epics or work items that every filter keeps, or why one is refused. A work item is also found by its epic. */
export function workHolding(terms: string[]): ((x: { id: string; epic?: string }) => boolean) | string {
  const tests: ((x: { id: string; epic?: string }) => boolean)[] = [];
  for (const term of terms) {
    const found = holding(term);
    if (typeof found === "string") return found;
    const { group } = definition(term.split(":")[0]!)!;
    const byItem = group.kinds.includes("work_item");
    const ids = new Set(found.filter((h) => h.kind === (byItem ? "work_item" : "epic")).map((h) => h.id));
    tests.push((x) => ids.has(byItem ? x.id : (x.epic ?? x.id)));
  }
  return (x) => tests.every((t) => t(x));
}

function seed() {
  turnGroup("prj_web", "planning", "work_item", true);
  const set = (kind: string, id: string, attributes: ItemAttributeChange["attributes"]) => {
    const said = changeItem(kind, id, { attributes, quiet: true });
    if (said) throw new Error(`attribute seed: ${said}`);
  };
  set("project", "prj_acme", { "client-project": { "billing-code": "ACME-2041", engaged: "2026-11-03", "service-level": "gold", rate: { amount: "185", currency: "USD" }, "client-contact": "priya@example.com" } });
  set("project", "prj_web", {
    "client-project": {
      "billing-code": "ACME-2042",
      engaged: "2026-12-01",
      "service-level": "standard",
      email: [{ value: "priya@example.com", label: "Accounts" }],
      phone: [{ value: "+1 310 555 0142", label: "Mobile" }, { value: "+1 310 555 0177", label: "Office" }],
    },
    "project-details": { phase: "build" },
  });
  set("project", "prj_report", { "client-project": { "service-level": "retainer" } });
  set("site", "northwind-www", { "client-deliverable": { "billing-code": "ACME-2041", delivered: "2026-12-11", "approved-by": "priya@example.com", margin: 32 } });
  set("application", "booking", { "client-deliverable": { "billing-code": "ACME-2042" } });
  set("site", "marketing", { "client-deliverable": { "billing-code": "ACME-2041", delivered: "2026-12-11" } });
  set("application", "shop", { "client-deliverable": { "billing-code": "ACME-2042", margin: 28 } });
  set("automation", "script-001", { review: { "review-on": "2027-01-15", reviewed: false } });
  set("collection", "col-001", { review: { "review-on": "2027-02-01" } });
  set("knowledge_page", "kp-seed-1", { review: { "review-on": "2027-03-01", reviewed: true } });
  set("prompt", "prompt-001", { review: { "review-on": "2027-01-20" } });
  set("resource", "res-001", { "client-deliverable": { "billing-code": "ACME-2041" } });
  set("webhook_source", "email-events", { review: { "review-on": "2027-01-10" } });
  set("asset", "ast-001", { "client-deliverable": { "billing-code": "ACME-2041", delivered: "2026-12-11" } });
  set("asset", "ast_research", { "client-deliverable": { "billing-code": "ACME-2041", delivered: "2026-12-11", "approved-by": "priya@example.com", margin: 32 } });
  set("resource_folder", "global/documentation", { "client-deliverable": { "billing-code": "ACME-2041" } });
  set("connection", "trino/acme-warehouse", { review: { "review-on": "2027-01-15", reviewed: true, hours: 2, runbook: "https://example.com/runbooks/warehouse" } });
  set("work_item", "kp_wi_23", { planning: { priority: "high", department: "stores" }, estimate: { "time-estimate": "6h 30m" } });
  set("work_item", "kp_wi_26", { planning: { priority: "high", department: "web" }, estimate: { "time-estimate": "1h 30m" } });
  set("work_item", "kp_wi_24", { planning: { priority: "low" } });
}
seed();
