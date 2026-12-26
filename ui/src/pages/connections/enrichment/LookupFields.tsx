import { Database, BookOpen, Table2 } from "lucide-react";

import { useConnectionsOfKind } from "@/api/admin/hooks/connectionList";
import { findDatasets, findDefinitions, type CatalogThing } from "@/api/admin/hooks/enrichmentRules";
import { SegmentField } from "@/components/ui/choice-field";
import { PickOneField } from "@/components/ui/picker";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { TextAreaField } from "@/components/ui/text-field";
import type { PickItem, PickSource } from "@/lib/picker";
import { fieldItems, guessFor, itemOf, namesIn, typedField, typedValue, valueAt, valueItems, readJson } from "./fields";
import { isField, mayLack, queryProblem, type Adds, type RuleDraft } from "./draft";

// What a rule adds: the result of a query, or what the catalog knows (#3466).

export interface LookupProps {
  d: RuleDraft;
  set: (part: Partial<RuleDraft>) => void;
}

function useTrinoSource(): PickSource {
  const { data, isPending, isError, refetch } = useConnectionsOfKind("trino");
  return {
    word: ["connection", "connections"], placeholder: "Search Trino connections", loading: isPending, failed: isError, onRetry: () => void refetch(),
    items: data?.map((c) => ({ id: c.name, name: c.name, detail: c.description, icon: Database })),
    whenEmpty: "There is no Trino connection yet.",
  };
}

/** What :name stands for. */
function ValueField({ name, d, set }: LookupProps & { name: string }) {
  const items = valueItems(readJson(d.answer), readJson(d.args));
  const value = d.values[name] ?? null;
  return (
    <PickOneField
      label={`Value of :${name}`}
      required
      missing={`Choose what :${name} stands for.`}
      source={{ word: ["value", "values"], placeholder: "Search fields, or type a value", items, accept: typedValue, hint: "Or type a value that is always the same." }}
      known={value ? [items.find((i) => i.id === value) ?? itemOf(value)] : []}
      value={value}
      onChange={(id) => set({ values: { ...d.values, [name]: id ?? "" } })}
    />
  );
}

function QueryFields({ d, set }: LookupProps) {
  const source = useTrinoSource();
  // A new name takes the field that is called the same.
  const write = (sql: string) => {
    const items = valueItems(readJson(d.answer), readJson(d.args));
    const found = namesIn(sql).filter((n) => d.values[n] === undefined).map((n): [string, string] => [n, guessFor(n, items) ?? ""]).filter(([, id]) => id);
    set({ sql, values: { ...d.values, ...Object.fromEntries(found) } });
  };
  return (
    <>
      <PickOneField label="Trino connection" required missing="Choose a connection." source={source} known={d.connection ? [{ id: d.connection, name: d.connection, icon: Database }] : []} value={d.connection} onChange={(connection) => set({ connection })} />
      <TextAreaField label="Query" required missing="Write the query." code rows={6} max={20_000} help="Write a colon and a name where a value comes in, such as :store_id. At most 1,000 rows are added." value={d.sql} onChange={write} check={queryProblem} />
      {namesIn(d.sql).map((name) => <ValueField key={name} name={name} d={d} set={set} />)}
    </>
  );
}

const THINGS = {
  dataset: { label: "Dataset", icon: Table2, find: findDatasets, word: ["dataset", "datasets"], missing: "Choose a dataset, or a field of the answer that names one.", help: "What the catalog knows about it is added: description, columns, owners. Choose one, or a field of the answer that holds its reference." },
  definition: { label: "Definition", icon: BookOpen, find: findDefinitions, word: ["definition", "definitions"], missing: "Choose a definition, or a field of the answer that names one.", help: "A word, tag, domain or data product from the catalog. Choose one, or a field of the answer that holds its reference." },
} as const;

const KINDS: Record<string, string> = { glossary_term: "Word", tag: "Tag", domain: "Domain", data_product: "Data product", glossary_group: "Group of words" };

function CatalogField({ d, set, adds }: LookupProps & { adds: "dataset" | "definition" }) {
  const { label, icon, find, word, missing, help } = THINGS[adds];
  const answer = readJson(d.answer);
  const fields = fieldItems(answer).filter((i) => typeof valueAt(answer, i.name) === "string");
  const itemFor = (t: CatalogThing): PickItem => ({ id: t.reference, name: t.name, group: "Always the same", icon, detail: [t.kind && (KINDS[t.kind] ?? t.kind), t.connection && `On ${t.connection}`, t.description].filter(Boolean).join(". ") });
  const search = async (q: string, signal: AbortSignal) => {
    const has = fields.filter((f) => f.name.toLowerCase().includes(q.trim().toLowerCase()));
    return { items: [...(await find(q, signal)).map(itemFor), ...has] };
  };
  const known = d.ref ? [isField(d.ref) ? itemOf(d.ref) : { id: d.ref, name: d.ref, icon }] : [];
  return <PickOneField label={label} required missing={missing} help={help} source={{ word: [...word], placeholder: `Search ${word[1]}`, search, accept: (text) => (text.trim().startsWith("$.") ? typedField(text) : null) }} known={known} value={d.ref} onChange={(ref) => set({ ref })} />;
}

const ADDS: { value: Adds; label: string }[] = [{ value: "query", label: "Result of a query" }, { value: "dataset", label: "A dataset" }, { value: "definition", label: "A definition" }];

export function LookupFields({ d, set }: LookupProps) {
  const lacks = mayLack(d);
  return (
    <>
      <SegmentField label="What it adds" value={d.adds} onChange={(adds) => set({ adds: adds as Adds, ref: null })} options={ADDS} />
      {d.adds === "query" ? <QueryFields d={d} set={set} /> : <CatalogField key={d.adds} d={d} set={set} adds={d.adds} />}
      {lacks.length > 0 && (
        <Note>
          If an answer has no {lacks.slice(0, 3).map((f) => `“${f.slice(2)}”`).join(" or ")}, the lookup fails and the assistant gets a warning.{" "}
          <Button type="button" variant="link" className="px-0" onClick={() => set({ when: "fields", fields: lacks })}>Apply it only when it is there</Button>
        </Note>
      )}
    </>
  );
}
