import { useState } from "react";

import type { DefinitionKind } from "@/api/portal/catalog";
import { useCatalogTable } from "@/api/portal/hooks/catalogTables";
import { USES_AT_ONCE } from "@/api/portal/hooks/definitions";
import { SegmentField } from "@/components/ui/choice-field";
import { PickManyField, PickOneField } from "@/components/ui/picker";
import type { PickItem } from "@/lib/picker";
import { plural } from "@/lib/values";
import { chosenItem, groupsWithout, tagsWithout } from "../parts/definitionSource";
import { SmallForm } from "../parts/sending";
import { sayMeanwhile } from "../parts/useCatalogWriting";
import { columnSource, tableSource } from "./placeSource";
import type { DefinitionWriting } from "./useDefinitionWriting";
import { quoted, sayPlaces, WORDS } from "./words";

/** What the forms and the menu need to know of one. The list has it, and so does its page. */
export interface Known {
  reference: string;
  kind: DefinitionKind;
  name: string;
  description?: string;
  parent?: string;
  parent_name?: string;
  children: number;
  tables: number;
  columns: number;
  hidden: number;
}

interface FormProps {
  about: Known;
  writing: DefinitionWriting;
  onClose: () => void;
}

function Columns({ value, onChange }: { value: string[]; onChange: (ids: string[]) => void }) {
  const [table, setTable] = useState<PickItem | null>(null);
  return (
    <>
      <PickOneField label="Table" required missing="Choose the table that has the columns." source={tableSource()} value={table?.id ?? null} known={table ? [table] : []} onChange={(_, item) => { setTable(item); onChange([]); }} />
      {table && <ColumnsOf key={table.id} reference={table.id} value={value} onChange={onChange} />}
    </>
  );
}

function ColumnsOf({ reference, value, onChange }: { reference: string; value: string[]; onChange: (ids: string[]) => void }) {
  const { data, isPending, isError, refetch } = useCatalogTable(reference);
  return <PickManyField label="Columns" required missing="Choose at least one." source={columnSource(data, isPending, isError, () => void refetch())} value={value} onChange={onChange} max={USES_AT_ONCE} />;
}

/** Puts a term or a tag on tables or columns, or tables into a domain or a data product. */
export function PutForm({ about, writing, onClose }: FormProps) {
  const words = WORDS[about.kind];
  const [what, setWhat] = useState("tables");
  const [chosen, setChosen] = useState<string[]>([]);
  const label = chosen.length ? `Add ${plural(chosen.length, what === "tables" ? "table" : "column")}` : "Add";
  return (
    <SmallForm title={words.put} about={quoted(about.name)} dirty={chosen.length > 0} label={label} doing="Adding…" failed="Nothing was added" onClose={onClose} say={sayMeanwhile} onSend={() => writing.put(about, chosen)}>
      {!words.tables && <SegmentField label="Put it on" value={what} onChange={(v) => { setWhat(v); setChosen([]); }} options={[{ value: "tables", label: "Whole tables" }, { value: "columns", label: "Single columns" }]} />}
      {what === "tables"
        ? <PickManyField label="Tables" help={about.kind === "domain" ? "A table that is in another domain moves here." : undefined} required missing="Choose at least one." source={tableSource(about.kind === "domain")} value={chosen} onChange={setChosen} max={USES_AT_ONCE} />
        : <Columns value={chosen} onChange={setChosen} />}
    </SmallForm>
  );
}

export function MoveForm({ about, writing, onClose }: FormProps) {
  const was = about.parent ?? null;
  const [group, setGroup] = useState<PickItem | null>(was ? chosenItem("glossary_node", was, about.parent_name ?? was) : null);
  const same = (group?.id ?? null) === was;
  const send = () => (same ? Promise.resolve() : writing.move(about, group));
  return (
    <SmallForm title="Move to another group" about={quoted(about.name)} dirty={!same} label="Move" doing="Moving…" failed="It was not moved" onClose={onClose} say={sayMeanwhile} onSend={send}>
      <PickOneField label="Group" help="Leave it empty for no group." source={groupsWithout(about.reference)} value={group?.id ?? null} known={group ? [group] : []} onChange={(_, item) => setGroup(item)} />
    </SmallForm>
  );
}

/** Two tags for one thing become one. `into` is the one that is offered first. */
export function JoinForm({ about, into, writing, onClose, onJoined }: FormProps & { into?: PickItem; onJoined: (reference: string) => void }) {
  const [tag, setTag] = useState<PickItem | null>(into ?? null);
  const name = quoted(about.name);
  const places = sayPlaces(about);
  const send = async () => {
    await writing.join(about, tag!);
    onJoined(tag!.id);
  };
  return (
    <SmallForm title="Put two tags together" about={`${name}, ${places ? `on ${places}` : "not used"}`} dirty={tag !== null} label="Put them together" doing="Working…" failed="Nothing has changed" onClose={onClose} say={sayMeanwhile} onSend={send}>
      <PickOneField
        label="The tag that stays"
        help={`All tables and columns tagged ${name} will get this tag instead, and ${name} will be deleted${about.description ? ", with what is written about it" : ""}.`}
        required
        missing="Choose the tag that stays."
        source={tagsWithout(about.reference)}
        value={tag?.id ?? null}
        known={tag ? [tag] : []}
        onChange={(_, item) => setTag(item)}
      />
    </SmallForm>
  );
}
