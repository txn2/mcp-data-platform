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
      label="Count"
      required
      help="The number that the code receives. A call that sends 500 invoices counts as 1 call or as 500 entries."
      reason={names.length === 0 ? "Each call counts as one, because these operations contain no known list." : undefined}
      value={d.counted || SELF}
      onChange={(v) => set({ counted: v === SELF ? "" : v })}
      options={[{ value: SELF, label: "Each call" }, ...names.map((n) => ({ value: n, label: `Each entry of “${n}”` }))]}
    />
  );
}

function Plan({ d, set }: Pick<FormProps, "d" | "set">) {
  return (
    <RadioField
      label="For calls of automations"
      value={d.plan}
      onChange={(plan) => set({ plan })}
      options={[
        { value: "each", label: "Check each call", help: "If an automation sends 5 lists, the first two can be sent before the third is stopped." },
        { value: "plan", label: "Check the whole run", help: "The portal collects all calls of the run and sends them only after the policy allows them." },
      ]}
      under={{ plan: <NumberField label="Allowed increase after approval" required unit="%" min={0} max={100} value={d.margin} onChange={(margin) => set({ margin })} help="Some automations run again after approval. With 10%, a run with 100 approved calls can send up to 110." /> }}
    />
  );
}

const FIELD = /^[\w"-]+(\.[\w"-]+)+$/;
const typed = (text: string): PickItem | null => (FIELD.test(text.trim()) ? { id: text.trim(), name: text.trim(), detail: "Cannot be checked", icon: Shield, fresh: "Entered" } : null);

function Protected({ connection, d, set, fields }: FormProps & { fields: CallField[] }) {
  const sql = connection.kind === "trino";
  const items = fields.map((f): PickItem => ({ id: f.id, name: f.id, detail: f.kind, icon: Shield }));
  return (
    <PickManyField
      label="Protected fields"
      help={sql
        ? "People can still select these columns and see the value that the code returns. Queries that use them in another way, for example to filter or sort, are rejected so that the values cannot be derived."
        : "The code hides these fields. If the code fails, the original response is never returned."}
      source={{ word: sql ? ["column", "columns"] : ["field", "fields"], placeholder: sql ? "catalog.schema.table.column" : "Search fields, or enter one", items, accept: typed, hint: sql ? "Enter a column with its catalog, schema and table, such as hive.hr.employees.salary." : "You can also enter one, such as body.customer.phone.", whenEmpty: sql ? "Enter a column with its catalog, schema and table." : "The fields are not known. Enter one, such as body.phone." }}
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
        { value: "hold", label: "Hold the call for approval", help: "An administrator must approve the call before it is sent." },
        { value: "deny", label: "Reject the call", help: "The person can try again." },
      ]
    : [
        { value: "fail", label: "Return an error", help: "The person sees an error and no data. Changes made by the call are kept." },
        { value: "original", label: "Return the original response", help: "The call works, but no fields are hidden or added.", reason: d.protect.length ? "Not available while fields are protected, because the original response would show them." : undefined },
      ];
  return (
    <>
      <NumberField label="Timeout" required decimals unit="seconds" min={0.1} max={60} example="2" value={d.seconds} onChange={(seconds) => set({ seconds })} help="The maximum time that each call waits. Default: 2. Maximum: 60." />
      <RadioField label="If the code fails or times out" value={d.onFailure} onChange={(onFailure) => set({ onFailure })} options={options} />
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
