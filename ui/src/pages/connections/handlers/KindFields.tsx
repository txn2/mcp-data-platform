import { ListField, RadioField } from "@/components/ui/choice-field";
import { PickManyField } from "@/components/ui/picker";
import { NumberField } from "@/components/ui/quantity-field";
import { Shield } from "lucide-react";
import type { PickItem } from "@/lib/picker";
import type { FormProps } from "./HandlerSheet";
import { useCallFields, type CallField } from "./operationSource";

const MOST_PROTECTED = 50;
const SELF = "-";

function Counted({ d, set, fields }: Pick<FormProps, "d" | "set"> & { fields: CallField[] }) {
  const lists = fields.filter((f) => f.id.startsWith("body.") && f.kind.startsWith("List")).map((f) => f.name);
  const names = [...new Set([...lists, d.counted].filter(Boolean))];
  return (
    <ListField
      label="What is counted"
      required
      help="The code gets this number. A call that sends 500 invoices is one call, or 500 entries."
      reason={names.length === 0 ? "Each call counts as one: the portal knows no list that these operations send." : undefined}
      value={d.counted || SELF}
      onChange={(v) => set({ counted: v === SELF ? "" : v })}
      options={[{ value: SELF, label: "The call itself. Each call counts as one" }, ...names.map((n) => ({ value: n, label: `Each entry of “${n}”` }))]}
    />
  );
}

function Plan({ d, set }: Pick<FormProps, "d" | "set">) {
  return (
    <RadioField
      label="When an automation makes the calls"
      value={d.plan}
      onChange={(plan) => set({ plan })}
      options={[
        { value: "each", label: "Decide about each call", help: "If an automation sends 5 lists, the first two can be sent before the third one is stopped." },
        { value: "plan", label: "Decide once for the whole run", help: "The portal collects everything the run would send, and sends nothing until the policy has decided." },
      ]}
      under={{ plan: <NumberField label="How much more a second run may send" required unit="%" min={0} max={100} value={d.margin} onChange={(margin) => set({ margin })} help="Some automations have to run again after the approval. With 10%, a run with 100 approved calls may send 110." /> }}
    />
  );
}

const FIELD = /^[\w"-]+(\.[\w"-]+)+$/;
const typed = (text: string): PickItem | null => (FIELD.test(text.trim()) ? { id: text.trim(), name: text.trim(), detail: "The portal cannot check it", icon: Shield, fresh: "Typed" } : null);

function Protected({ connection, d, set, fields }: FormProps & { fields: CallField[] }) {
  const sql = connection.kind === "trino";
  const items = fields.map((f): PickItem => ({ id: f.id, name: f.id, detail: f.kind, icon: Shield }));
  return (
    <PickManyField
      label="Protected fields"
      help={sql
        ? "People can still select these columns, and get what the code makes of them. A query that uses one in another way, for example to filter or sort, is refused. So nobody can find out the value."
        : "The code hides these. If the code fails, people never get the answer unchanged."}
      source={{ word: sql ? ["column", "columns"] : ["field", "fields"], placeholder: sql ? "catalog.schema.table.column" : "Search fields, or type one", items, accept: typed, hint: sql ? "Type a column with its catalog, schema and table, such as hive.hr.employees.salary." : "Or type one, such as body.customer.phone.", whenEmpty: sql ? "Type a column with its catalog, schema and table." : "The portal has no list of the fields here. Type one, such as body.phone." }}
      known={d.protect.map((id) => ({ id, name: id }))}
      value={d.protect}
      max={MOST_PROTECTED}
      onChange={(protect) => set({ protect, ...(protect.length > 0 && { onFailure: "fail" }) })}
    />
  );
}

function Failing({ kind, d, set }: FormProps) {
  const options = kind === "policy"
    ? [
        { value: "hold", label: "The call waits for an administrator", help: "Nothing is sent without a check, and nothing is lost." },
        { value: "deny", label: "The call is refused", help: "The person can try again." },
      ]
    : [
        { value: "fail", label: "The call fails", help: "The person sees that this transform failed, and gets no data. A change that the call made stays." },
        { value: "original", label: "People get the answer unchanged", help: "The call works, and nothing is hidden or added.", reason: d.protect.length ? "Not possible while fields are protected, because people would see them." : undefined },
      ];
  return (
    <>
      <NumberField label="Longest time" required decimals unit="seconds" min={0.1} max={60} example="2" value={d.seconds} onChange={(seconds) => set({ seconds })} help="Each call waits this long at most. Usual is 2. The most is 60." />
      <RadioField label="If the code fails or takes too long" value={d.onFailure} onChange={(onFailure) => set({ onFailure })} options={options} />
    </>
  );
}

/** What a policy, a transform or a watch asks besides its calls. */
export function KindFields(props: FormProps) {
  const { kind, connection, d } = props;
  const { sent, answered } = useCallFields(connection, d.operations);
  if (kind === "watch") return null;
  return (
    <>
      {kind === "policy" && <><Counted {...props} fields={sent} /><Plan {...props} /></>}
      {kind === "transform" && <Protected {...props} fields={answered} />}
      <Failing {...props} />
    </>
  );
}
