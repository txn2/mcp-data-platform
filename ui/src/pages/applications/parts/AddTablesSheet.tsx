import { useState } from "react";

import { useAddSchema } from "@/api/applications/parts";
import type { Application } from "@/api/applications/types";
import { RadioField } from "@/components/ui/choice-field";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextField } from "@/components/ui/text-field";
import { schemaSource, useDatabaseSource } from "../make/databaseSource";
import { asSchema, checkSchema, schemaProblem } from "../make/draft";
import { lastOf, type AppPage } from "../page/asks";
import { Buttons, refusal } from "../work/buttons";

/** Which database, and a new schema in it or one that is there. */
function useTables(application: Application) {
  const { source, databases, none } = useDatabaseSource(true);
  const suggested = asSchema(application.name);
  const [picked, setPicked] = useState<string | null>(null);
  const [from, setFrom] = useState<"new" | "old">("new");
  const [name, setName] = useState(suggested);
  const [old, setOld] = useState<string | null>(null);
  const connection = picked ?? (databases.length === 1 ? databases[0]!.connection : null);
  return {
    source, none, connection, from, setFrom, name, setName, old, setOld,
    several: databases.length !== 1,
    database: databases.find((d) => d.connection === connection),
    schema: from === "new" ? name : old,
    dirty: picked !== null || old !== null || name !== suggested,
    pick: (next: string | null) => { setPicked(next); setOld(null); },
  };
}

function Schema({ tables: { from, name, setName, old, setOld, database, connection } }: { tables: ReturnType<typeof useTables> }) {
  if (from === "new") return <TextField label="Name of the new schema" required max={63} value={name} onChange={(v) => setName(asSchema(v) || v)} check={(v) => checkSchema(v) || schemaProblem(v, database)} help="Small letters, numbers and _." />;
  return <PickOneField label="Schema" required missing="Choose a schema." source={schemaSource(database)} value={old} onChange={(next) => setOld(next)} reason={connection ? undefined : "Choose a database first."} />;
}

/** Gives the application tables of its own (#3373). */
export function AddTablesSheet({ detail, id, onClose }: AppPage & { onClose: () => void }) {
  const tables = useTables(detail.application);
  const { none, connection, schema } = tables;
  const add = useAddSchema(id);
  return (
    <Sheet
      open
      title="Add database tables"
      about={detail.application.name}
      onClose={onClose}
      dirty={tables.dirty}
      busy={add.isPending}
      onSubmit={() => connection && schema && add.mutate({ connection, schema }, { onSuccess: onClose })}
      failure={refusal("The tables were not added.", add.error)}
      footer={<Buttons onClose={onClose} act="Add tables" busy={add.isPending} doing="Adding…" again={add.isError} reason={none ? "There is no database for applications." : undefined} />}
    >
      {none && <Note tone="warn" title="There is no database for applications yet.">An administrator can add one under Connections, with the kind “Application database”.</Note>}
      {tables.several && <PickOneField label="Database" required missing="Choose a database." source={tables.source} value={connection} onChange={(next) => tables.pick(next)} />}
      <RadioField
        label="Tables"
        value={tables.from}
        onChange={tables.setFrom}
        options={[
          { value: "new", label: "Start with empty tables", help: "A new schema is created for this application." },
          { value: "old", label: "Use existing tables", help: "The application takes over a schema that no other application uses." },
        ]}
      />
      <Schema tables={tables} />
      {detail.application.environments.length > 1 && <p className="text-muted-foreground">{lastOf(detail).name} uses this schema. Each other environment gets empty tables of its own.</p>}
    </Sheet>
  );
}
