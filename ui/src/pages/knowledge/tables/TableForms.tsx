import { useState } from "react";

import type { Owner } from "@/api/portal/catalog";
import { useSuggestions, versionOf, type CatalogTable } from "@/api/portal/hooks/catalogTables";
import { RadioField } from "@/components/ui/choice-field";
import { PickManyField, PickOneField } from "@/components/ui/picker";
import { TextField } from "@/components/ui/text-field";
import type { PickItem, PickSource } from "@/lib/picker";
import { usePeopleSource } from "@/lib/pickerPeople";
import { plural } from "@/lib/values";
import { chosenItem, DOMAINS, TAGS, TERMS } from "../parts/definitionSource";
import { SmallForm } from "../parts/sending";
import { sayMeanwhile, type CatalogWriting } from "../parts/useCatalogWriting";
import { ROLES, roleOf } from "./words";

const MANY = 50;
const NAME_MAX = 120;
const FACT_MAX = 500;

export interface TableFormProps {
  table: CatalogTable;
  nameOf: (value: string) => string;
  writing: CatalogWriting;
  onClose: () => void;
}

export function OwnerForm({ table, writing, onClose }: TableFormProps) {
  const people = usePeopleSource();
  const [person, setPerson] = useState<PickItem | null>(null);
  const [role, setRole] = useState("technical_owner");
  const owners = table.aspects.owners ?? [];
  const twice = person && owners.some((o) => o.owner.toLowerCase() === person.id && (o.type ?? "") === role);
  return (
    <SmallForm
      title="Who looks after it?"
      about={table.name}
      dirty={person !== null}
      label="Add"
      doing="Adding…"
      failed="Nothing was added"
      onClose={onClose}
      say={sayMeanwhile} onSend={() => writing.change({ reference: table.reference, aspect: "owners", action: "add", item: { owner: person!.id, type: role } satisfies Owner }, `${person!.name} looks after it now`)}
    >
      <PickOneField label="Person" required missing="Choose a person." source={people} value={person?.id ?? null} known={person ? [person] : []} onChange={(_, item) => setPerson(item)} error={twice ? `${person.name} is ${roleOf(role).toLowerCase()} already. Choose another role below.` : undefined} />
      <RadioField label="As" value={role} onChange={setRole} options={ROLES} />
    </SmallForm>
  );
}

const DOMAIN_NEW = ["It is in no domain now", "It is in"];

export function DomainForm({ table, nameOf, writing, onClose }: TableFormProps) {
  const was = table.aspects.domain ?? null;
  const [domain, setDomain] = useState<PickItem | null>(was ? chosenItem("domain", was, nameOf(was)) : null);
  const id = domain?.id ?? null;
  const send = () => (id === was ? Promise.resolve() : writing.write(table.reference, "domain", id, versionOf(table.versions, "domain"), domain ? `${DOMAIN_NEW[1]} ${domain.name} now` : DOMAIN_NEW[0]!));
  return (
    <SmallForm title="Which domain is it in?" about={table.name} dirty={id !== was} label="Save" doing="Saving…" failed="It was not saved" onClose={onClose} say={sayMeanwhile} onSend={send}>
      <PickOneField label="Domain" help="One at most. Leave it empty for none." source={DOMAINS} value={id} known={domain ? [domain] : []} onChange={(_, item) => setDomain(item)} />
    </SmallForm>
  );
}

const sameWords = (a: string[], b: string[]) => a.length === b.length && a.every((x) => b.includes(x));

/** All the tags, or all the terms, chosen in one field. */
function ManyForm({ table, nameOf, writing, onClose, part }: TableFormProps & { part: "tags" | "glossary_terms" }) {
  const was = table.aspects[part] ?? [];
  const [chosen, setChosen] = useState(was);
  const tags = part === "tags";
  const known = was.map((id) => (tags ? chosenItem("tag", id, id) : chosenItem("glossary_term", id, nameOf(id))));
  const send = () => (sameWords(was, chosen) ? Promise.resolve() : writing.write(table.reference, part, chosen.length ? chosen : null, versionOf(table.versions, part), tags ? "The tags are saved" : "The terms are saved"));
  return (
    <SmallForm title={tags ? "Tags" : "Terms"} about={table.name} dirty={!sameWords(was, chosen)} label="Save" doing="Saving…" failed="They were not saved" onClose={onClose} say={sayMeanwhile} onSend={send}>
      {tags
        ? <PickManyField label="Tags" help="A word that is not in the list becomes a new tag. It says so before you choose it." source={TAGS} value={chosen} known={known} onChange={setChosen} max={MANY} />
        : <PickManyField label="Terms from the glossary" source={TERMS} value={chosen} known={known} onChange={setChosen} max={MANY} />}
    </SmallForm>
  );
}

export const TagsForm = (props: TableFormProps) => <ManyForm {...props} part="tags" />;
export const TermsForm = (props: TableFormProps) => <ManyForm {...props} part="glossary_terms" />;

/** A word that other tables have, or a new one. */
export function useWordSource(what: "facts" | "headings", taken: string[] = []): PickSource {
  const { data, isPending, isError, refetch } = useSuggestions(what);
  const [one, many] = what === "facts" ? ["name", "names"] : ["heading", "headings"];
  return {
    word: [one!, many!],
    placeholder: `Search ${many}, or type a new one`,
    items: (data ?? []).map(({ value, count }) => ({ id: value, name: value, detail: `On ${plural(count, "other table")}`, reason: taken.includes(value) ? "It is there already. Change it with its pencil" : undefined })),
    loading: isPending,
    failed: isError,
    onRetry: () => void refetch(),
    create: { label: `Use the new ${one}`, make: (name) => (name.trim() && !taken.includes(name.trim()) && [...name.trim()].length <= NAME_MAX ? { id: name.trim(), name: name.trim(), detail: `A new ${one}`, fresh: "New" } : null) },
  };
}

/** One more fact about the table, or another value of one. */
export function FactForm({ fact, ...props }: TableFormProps & { fact?: string }) {
  return fact === undefined ? <NewFact {...props} /> : <ChangeFact {...props} fact={fact} />;
}

const aboutFact = { label: "Save", doing: "Saving…", failed: "It was not saved", say: sayMeanwhile };
const valueField = { required: true, missing: "Write something, or cancel.", max: FACT_MAX, example: "5:10 AM" };

function NewFact({ table, writing, onClose }: TableFormProps) {
  const [name, setName] = useState<string | null>(null);
  const [value, setValue] = useState("");
  const names = useWordSource("facts", Object.keys(table.aspects.custom_properties ?? {}));
  const send = () => writing.change({ reference: table.reference, aspect: "custom_properties", action: "add", item: { name: name!, value: value.trim() } }, "Saved");
  return (
    <SmallForm {...aboutFact} title="Add a fact" about={table.name} dirty={value !== "" || name !== null} onClose={onClose} onSend={send}>
      <PickOneField label="Name" required missing="Choose or type a name." source={names} value={name} known={name ? [{ id: name, name }] : []} onChange={(id) => setName(id)} />
      <TextField {...valueField} label="What to say" value={value} onChange={setValue} />
    </SmallForm>
  );
}

function ChangeFact({ table, writing, onClose, fact }: TableFormProps & { fact: string }) {
  const was = table.aspects.custom_properties?.[fact] ?? "";
  const [value, setValue] = useState(was);
  const item = { name: fact, value: value.trim() };
  const send = () => (item.value === was ? Promise.resolve() : writing.change({ reference: table.reference, aspect: "custom_properties", action: "set", item, was: { name: fact, value: was } }, "Saved"));
  return (
    <SmallForm {...aboutFact} title={`Change “${fact}”`} about={table.name} dirty={value !== was} onClose={onClose} onSend={send}>
      <TextField {...valueField} label="Value" value={value} onChange={setValue} />
    </SmallForm>
  );
}
