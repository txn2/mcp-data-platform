import { useState } from "react";
import { attributeValueID, type AttributeDefinition, type Money } from "@/api/portal/hooks/attributes";
import { Button } from "@/components/ui/button";
import { ListField } from "@/components/ui/choice-field";
import { AttributeField } from "./AttributeFields";
import { newEntry, type DraftEntry, type EditableAttribute } from "./attributeDraft";
import { NUMBER_TYPES, refusalText } from "./attributeFormat";
import { ManagersLock } from "./ManagersLock";
import { compareWord, rememberValue, type DefinedAttribute, type Term, type TermOp } from "./attributeTerms";

// AttributeTermForm says what a filtered attribute's value must be (#3156),
// in the ways its type can be compared. A value that is a person's details, or
// that only managers see, is turned into the id of a stored value before it
// reaches the address, so those are found by the whole value and nothing else.

/** namedByID reports whether an attribute's values never go in an address as they are. */
const namedByID = (a: AttributeDefinition) => a.visibility === "managers" || ["email", "phone", "person"].includes(a.type);

/** opsOf is the comparisons an attribute offers, the one it starts with first. */
export function opsOf(a: AttributeDefinition): TermOp[] {
  if (a.type === "long_text") return namedByID(a) ? ["set", "not_set"] : ["contains", "set", "not_set"];
  if (namedByID(a)) return ["is", "set", "not_set"];
  if (a.type === "date" || NUMBER_TYPES.includes(a.type)) return ["between", "is", "after", "before", "set", "not_set"];
  if (a.type === "text" || a.type === "link") return ["is", "contains", "set", "not_set"];
  return ["is", "set", "not_set"];
}

function opLabel(a: AttributeDefinition, op: TermOp): string {
  switch (op) {
    case "set":
      return "is set";
    case "not_set":
      return "is not set";
    case "contains":
      return "contains";
    case "between":
      return "is between";
    case "before":
    case "after":
      return `is ${compareWord(a, op)}`;
    default:
      return "is";
  }
}

/** One box of a filter, read as the attribute's type; several options are chosen with boxes to tick. */
function boxOf(a: AttributeDefinition): EditableAttribute {
  const offered = { ...a, options: (a.options ?? []).map((o) => ({ key: o.key, label: o.retired ? `${o.label} (retired)` : o.label })) };
  return { ...offered, multiple: a.type === "choice" && !namedByID(a) };
}

/** written is what a box holds, as an address writes it. */
function written(a: AttributeDefinition, entries: DraftEntry[]): string {
  const words = entries.map((e) => e.text.trim()).filter(Boolean);
  if (words.length === 0) return "";
  return a.type === "money" ? `${words[0]} ${entries[0]!.currency}`.trim() : words.join("|");
}

/** asked is what a box holds, as the body of a request writes it. */
function asked(a: AttributeDefinition, entry: DraftEntry): string | Money {
  return a.type === "money" ? { amount: entry.text.trim(), currency: entry.currency } : entry.text.trim();
}

/** startOf is the boxes a filter already on the list opens with. */
function startOf(a: AttributeDefinition, current: Term | undefined): { op: TermOp; first: DraftEntry[]; second: DraftEntry[] } {
  const ops = opsOf(a);
  if (!current || !ops.includes(current.op)) return { op: ops[0]!, first: [], second: [] };
  const read = (s: string): DraftEntry[] => {
    if (a.type !== "money") return s.split("|").filter(Boolean).map((w) => newEntry("", w));
    const [amount = "", currency = ""] = s.split(" ");
    return amount ? [newEntry(currency, amount)] : [];
  };
  const [from = "", to = ""] = current.op === "between" ? current.value.split("..") : [current.value];
  return { op: current.op, first: read(from), second: read(to) };
}

/** wantsID is a value an address names by its id: "|" separates the options an address lists, so one holding it is too. */
const wantsID = (a: AttributeDefinition, value: string) => namedByID(a) || (a.type !== "choice" && value.includes("|"));

/** labelOf is an option's label. */
const labelOf = (box: ReturnType<typeof boxOf>, key: string) => box.options?.find((o) => o.key === key)?.label;

interface ValuesProps {
  box: EditableAttribute;
  range: boolean;
  first: DraftEntry[];
  second: DraftEntry[];
  onFirst: (entries: DraftEntry[]) => void;
  onSecond: (entries: DraftEntry[]) => void;
}

/** What the attribute is compared with. One end of a range may stay empty: "or more", "or less". */
function Values({ box, range, first, second, onFirst, onSecond }: ValuesProps) {
  const field = (label: string, entries: DraftEntry[], onChange: (entries: DraftEntry[]) => void) => (
    <AttributeField attribute={{ ...box, label, help: undefined }} required={!range} entries={entries} onChange={onChange} />
  );
  if (!range) return field("Value", first, onFirst);
  return <>{field("From", first, onFirst)}{field("To", second, onSecond)}</>;
}

export function AttributeTermForm({ found, current, onApply }: { found: DefinedAttribute; current?: Term; onApply: (t: Term) => void }) {
  const a = found.attribute;
  const [start] = useState(() => startOf(a, current));
  const [op, setOp] = useState(start.op);
  const [first, setFirst] = useState(start.first);
  const [second, setSecond] = useState(start.second);
  const [says, setSays] = useState("");
  const [asking, setAsking] = useState(false);
  const box = boxOf(a);
  const ops = opsOf(a);
  const compares = op !== "set" && op !== "not_set";
  const value = op === "between" ? `${written(a, first)}..${written(a, second)}` : written(a, first);
  const missing = compares && value.replace("..", "") === "" && (op === "between" ? "Fill in one of the two first." : "Fill in the value first.");

  const apply = async () => {
    setSays("");
    if (!compares) return onApply({ attribute: found.ref, op, value: "" });
    if (op !== "is" || !wantsID(a, value)) return onApply({ attribute: found.ref, op, value });
    setAsking(true);
    try {
      const id = await attributeValueID(found.ref, asked(a, first[0]!));
      if (!id) return setSays("Nothing you can open has this value.");
      rememberValue(id, labelOf(box, first[0]!.text) ?? value);
      onApply({ attribute: found.ref, op: "id", value: id });
    } catch (e) {
      setSays(refusalText(e, "The value could not be looked up."));
    } finally {
      setAsking(false);
    }
  };

  return (
    <form
      className="grid grid-cols-[minmax(0,1fr)] gap-3.5"
      onSubmit={(e) => {
        e.preventDefault();
        void apply();
      }}
    >
      {a.visibility === "managers" && <p className="text-muted-foreground"><ManagersLock /> Only managers see it.</p>}
      <ListField label="Match" required value={op} onChange={setOp} options={ops.map((o) => ({ value: o, label: opLabel(a, o) }))} />
      {compares && <Values box={box} range={op === "between"} first={first} second={second} onFirst={setFirst} onSecond={setSecond} />}
      {says && <p role="alert" className="text-destructive">{says}</p>}
      <Button type="submit" className="justify-self-start" reason={missing} busy={asking && "Looking it up…"}>Apply</Button>
    </form>
  );
}
