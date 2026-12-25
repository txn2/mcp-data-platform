import { useState } from "react";

import { useCreateApplication, useNameAvailable } from "@/api/applications/list";
import type { Application } from "@/api/applications/types";
import { RadioField } from "@/components/ui/choice-field";
import { PickOneField } from "@/components/ui/picker";
import { Rows } from "@/components/ui/rows";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import { Buttons, refusal } from "../work/buttons";
import { schemaSource, useDatabaseSource } from "./databaseSource";
import { asSchema, checkName, checkSchema, ENVIRONMENT, ENVIRONMENTS_MOST, inputOf, NAME_MOST, namesIn, newDraft, sayOrder, schemaOf, schemaProblem, type Draft } from "./draft";

interface PartProps {
  d: Draft;
  set: (part: Partial<Draft>) => void;
}

function NameField({ d, set, taken, free }: PartProps & { taken: string; free: boolean }) {
  return (
    <TextField
      label="Name"
      required
      max={NAME_MOST}
      example="order-system"
      value={d.name}
      onChange={(name) => set({ name: name.toLowerCase().replace(/[\s_]/g, "-") })}
      check={checkName}
      error={taken}
      help={free ? `The name will be ${d.name}. This name is available.` : "Small letters, numbers and dashes. The name is part of the web addresses of the application."}
    />
  );
}

/** Which tables it has. The other fields of the database wait until there is a yes. */
function Tables({ d, set }: PartProps) {
  const { source, databases, none } = useDatabaseSource(true);
  const database = databases.find((x) => x.connection === d.connection);
  const name = schemaOf(d);
  const wrong = d.connection ? schemaProblem(name, database) : "";
  return (
    <>
      <RadioField
        label="Does the application need its own database tables?"
        value={d.tables}
        onChange={(tables) => set({ tables })}
        options={[
          { value: "no", label: "No", help: "Its automations can still use data through connections. You can add a database later." },
          { value: "yes", label: "Yes", help: "Each environment gets its own tables, so tests do not change real data.", reason: none ? "You cannot use any database yet. An administrator can add one. You can create the application without a database now." : undefined },
        ]}
      />
      {d.tables === "yes" && (
        <>
          <PickOneField label="Database" required source={source} missing="Choose a database." value={d.connection} onChange={(connection) => set({ connection, schema: null })} />
          <RadioField
            label="Schema"
            help="The part of the database that holds the tables of this application."
            value={d.schemaFrom}
            onChange={(schemaFrom) => set({ schemaFrom })}
            options={[
              { value: "new", label: "Create a new schema", help: "It is created with the first release." },
              { value: "old", label: "Use an existing schema", help: "For tables that exist already." },
            ]}
            under={{
              new: <TextField label="Name of the new schema" max={50} value={d.schemaName} onChange={(schemaName) => set({ schemaName: asSchema(schemaName) || schemaName })} check={(v) => (v ? checkSchema(v) : "")} error={wrong} help={`Leave this empty to use the name of the application.${name && !wrong ? ` The schema will be ${name}.` : ""}`} />,
              old: <PickOneField label="Existing schema" required source={schemaSource(database)} reason={d.connection ? undefined : "Choose a database first."} missing="Choose a schema." value={d.schema} onChange={(schema) => set({ schema })} />,
            }}
          />
        </>
      )}
    </>
  );
}

/** Makes an application. What it is made of is added on its own page (#3367). */
export function NewApplicationSheet({ onClose, onMade }: { onClose: () => void; onMade: (app: Application) => void }) {
  const [start] = useState(newDraft);
  const [d, setD] = useState(start);
  const set = (part: Partial<Draft>) => setD((was) => ({ ...was, ...part }));
  const { free, taken } = useNameAvailable(d.name, checkName(d.name) === "");
  const create = useCreateApplication();
  return (
    <Sheet
      open
      title="New application"
      about="You become the owner."
      onClose={onClose}
      dirty={d !== start}
      busy={create.isPending}
      onSubmit={() => create.mutate(inputOf(d), { onSuccess: onMade })}
      failure={refusal("The application was not created.", create.error)}
      footer={<Buttons onClose={onClose} act="Create application" busy={create.isPending} doing="Creating…" again={create.isError} reason={taken || undefined} />}
    >
      <NameField d={d} set={set} taken={taken} free={free} />
      <TextAreaField label="Description" max={2_000} help="Say what the system does. People see the description in the list and in search results." value={d.description} onChange={(description) => set({ description })} />
      <div className="grid gap-1.5">
        <h3 className="font-semibold">Environments</h3>
        <p className="text-xs text-muted-foreground">Places where the application runs, such as one for tests and one for daily use. {sayOrder([...new Set(namesIn(d.environments))])}</p>
        <Rows label="Environments" one="environment" columns={ENVIRONMENT} rows={d.environments} onChange={(environments) => set({ environments })} max={ENVIRONMENTS_MOST} ordered />
      </div>
      <Tables d={d} set={set} />
    </Sheet>
  );
}
