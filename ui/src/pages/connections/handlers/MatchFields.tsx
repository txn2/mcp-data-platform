import { useSharePersonas } from "@/api/portal/hooks";
import { RadioField } from "@/components/ui/choice-field";
import { PickManyField } from "@/components/ui/picker";
import { Rows } from "@/components/ui/rows";
import type { PickItem } from "@/lib/picker";
import { addressItem, personaItem, usePeopleSource } from "@/lib/pickerPeople";
import type { RowColumn } from "@/lib/rows";
import { plural } from "@/lib/values";
import { PERSONA } from "./draft";
import type { FormProps } from "./HandlerSheet";
import { useCallFields, useOperationSource, type CallField } from "./operationSource";

const MOST = { operations: 50, people: 200, conditions: 10 };

function Operations({ connection, d, set }: FormProps) {
  const source = useOperationSource(connection);
  return (
    <RadioField
      label="Operations"
      value={d.only}
      onChange={(only) => set({ only })}
      options={[{ value: "all", label: "Every call" }, { value: "some", label: "Only these" }]}
      under={{ some: <PickManyField label="Which operations" required missing="Choose at least one operation, or choose “Every call”." source={source} known={d.operations.map((id) => ({ id, name: id }))} value={d.operations} max={MOST.operations} onChange={(operations) => set({ operations })} /> }}
    />
  );
}

const IN = [{ value: "path", label: "In the address" }, { value: "body", label: "In what is sent" }, { value: "query", label: "After the ? in the address" }];
const VALUE: RowColumn = { id: "equals", label: "is", placeholder: "Value", required: true };

/** Where the fields are known one is chosen, else its place and name are written. */
function columnsOf(fields: CallField[], used: string[]): RowColumn[] {
  if (fields.length === 0) return [{ id: "name", label: "Field", placeholder: "customer.id", code: true, required: true }, { id: "in", label: "Where", type: "list", options: IN }, VALUE];
  const known = new Set(fields.map((f) => f.id));
  const options = [...fields.map((f) => ({ value: f.id, label: f.name })), ...used.filter((id) => !known.has(id)).map((id) => ({ value: id, label: id.slice(id.indexOf(".") + 1) }))];
  return [{ id: "field", label: "Field", type: "list", options }, VALUE];
}

function Conditions({ connection, d, set, fields }: FormProps & { fields: CallField[] }) {
  if (connection.kind === "trino" || connection.kind === "s3") {
    return <div className="grid gap-1"><span className="font-semibold">Only when</span><p className="text-muted-foreground">{connection.kind === "trino" ? "A query has no fields that can be checked. The code can read the SQL." : "The code can read the bucket and the name of the file."}</p></div>;
  }
  const used = d.conditions.map((r) => String(r.cells.field ?? "")).filter(Boolean);
  const choices = fields.filter((f) => f.choices).slice(0, 3).map((f) => `${f.name} can be ${f.choices!.join(", ")}`);
  return (
    <div className="grid gap-1.5">
      <div>
        <span className="font-semibold">Only when</span> <span className="text-muted-foreground">Optional</span>
        <p className="text-xs text-muted-foreground">{d.conditions.length > 1 ? "All of these have to be true." : "For calls where a field has one exact value, such as currency is USD. For “more than 500”, the code decides."}{choices.length > 0 && ` ${choices.join(". ")}.`}</p>
      </div>
      <Rows label="Conditions" one="condition" repeats columns={columnsOf(fields, used)} rows={d.conditions} max={MOST.conditions} onChange={(conditions) => set({ conditions })} />
    </div>
  );
}

function People({ d, set }: Pick<FormProps, "d" | "set">) {
  const personas = useSharePersonas();
  const all = (personas.data?.personas ?? []).map(personaItem);
  const people = usePeopleSource({ accept: (text) => addressItem(text, "Not in the directory") }, {}, { before: all });
  const known = d.people.map((id): PickItem => all.find((p) => p.id === id) ?? { id, name: id.startsWith(PERSONA) ? id.slice(PERSONA.length) : id, ...(!id.startsWith(PERSONA) && { email: id }) });
  return (
    <RadioField
      label="Whose calls"
      required
      value={d.who || null}
      onChange={(who) => set({ who })}
      options={[
        { value: "all", label: "Everyone", help: "People, assistants, and automations that run for them." },
        { value: "some", label: "Only these people and personas" },
      ]}
      under={{ some: <PickManyField label="People and personas" required missing="Choose at least one, or choose “Everyone”." source={{ ...people, word: ["person or persona", "people and personas"], placeholder: "Search people and personas" }} known={known} value={d.people} max={MOST.people} note={d.people.length > 5 ? plural(d.people.length, "chosen", "chosen") : undefined} onChange={(next) => set({ people: next })} /> }}
    />
  );
}

/** Which calls a handler works on, and whose. */
export function MatchFields(props: FormProps) {
  const fields = useCallFields(props.connection, props.d.operations).sent;
  return (
    <>
      <Operations {...props} />
      <Conditions {...props} fields={props.d.only === "some" ? fields : []} />
      <People {...props} />
    </>
  );
}
