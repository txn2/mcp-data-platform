import { useState } from "react";

import { useTakeOver, type SchemaRow, type TakenOver } from "@/api/appdb/migrations";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Part } from "../Part";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { StateCard } from "../StateCard";
import { said } from "../words";
import { DifferenceItem } from "./Differences";
import { DIFFERENT, kindWord } from "./story";

const NOTHING = "Nothing was changed.";

/** Why the server refused, and what would make it possible. */
export function sayRefused(error: unknown): { text: string; settings: boolean } {
  const { message = "", status = 0 } = error as { message?: string; status?: number };
  if (/read[ _-]?only/i.test(message)) return { settings: true, text: `This connection is read only, so nothing can be recorded in the database. Turn off “Only reading” in the settings first. ${NOTHING}` };
  if (/create ?db|create databases?/i.test(message)) return { settings: true, text: `The portal has to build it in a test database first, and the user of this connection may not create databases. Give that user the right CREATEDB, or name another database server for tests in the settings. ${NOTHING}` };
  if (status >= 500 || status === 0) return { settings: false, text: `The database did not answer. ${NOTHING}` };
  return { settings: false, text: `${said(error)} ${NOTHING}` };
}

/** What stands in the way: things a migration cannot hold, or a result that is not the same. */
function InTheWay({ answer: { unsupported, differences } }: { answer: TakenOver }) {
  const things = unsupported ?? [];
  const not = differences ?? [];
  if (things.length > 0) {
    return (
      <Part title="The schema was not taken over">
        <p>It holds {plural(things.length, "thing")} that the portal cannot write as a migration. {NOTHING}</p>
        <ul aria-label="What cannot be written">{things.map((u) => <li key={`${u.kind}/${u.name}`} className="grid border-b py-2 last:border-b-0"><span className="text-xs text-muted-foreground">{kindWord(u.kind)}</span><code className="text-code wrap-anywhere">{u.name}</code></li>)}</ul>
        <p>Remove {things.length === 1 ? "it" : "them"} from the database, or leave the schema as it is.</p>
      </Part>
    );
  }
  return (
    <Part title="The schema was not taken over">
      <p>The portal wrote the migration and built the schema from it as a test. The result is not the same in {plural(not.length, "place")}. {NOTHING}</p>
      <ul aria-label="What is not the same">{not.map((d) => <DifferenceItem key={`${d.kind}/${d.object}`} difference={d} />)}</ul>
      <p className="text-xs text-muted-foreground">{DIFFERENT[2].text}</p>
    </Part>
  );
}

function TakeOverQuestion({ schema, onClose, onTake }: { schema: string; onClose: () => void; onTake: () => void }) {
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => !open && onClose()}
      title={`Take over the schema ${schema}?`}
      description={
        <div className="grid gap-2">
          <p>Its tables and data are not changed. The portal writes its structure down as migration 1 and records it in the database as applied.</p>
          <p>First it builds the schema from that migration in a test database. If the result is not the same, the schema is not taken over.</p>
          <p><b>This cannot be undone here.</b></p>
        </div>
      }
      confirmLabel="Take it over"
      onConfirm={onTake}
    />
  );
}

function Refusal({ error, onSettings }: { error: unknown; onSettings: () => void }) {
  const { text, settings } = sayRefused(error);
  return <Note tone="error" title="The schema was not taken over."><p>{text}</p>{settings && <Button variant="outline" className="mt-2" onClick={onSettings}>Open the settings</Button>}</Note>;
}

/** A schema that was made another way than with migrations. */
export function TakeOver({ name, schema, onSettings }: { name: string; schema: SchemaRow; onSettings: () => void }) {
  const [asked, setAsked] = useState(false);
  const take = useTakeOver(name, schema.name);
  const run = () => {
    setAsked(false);
    take.mutate(undefined, { onSuccess: ({ adopted }) => adopted && toast({ text: "The schema is taken over. Its structure is migration 1." }) });
  };
  const act = take.isError || take.data ? "Try again…" : "Take it over…";
  return (
    <>
      <StateCard tone="info" title="This schema has no migrations" actions={<Button disabled={take.isPending} onClick={() => setAsked(true)}>{take.isPending ? "Taking it over…" : act}</Button>}>
        <p>Its {plural(schema.tables, "table was", "tables were")} made another way. When you take the schema over, the portal writes its structure down as migration 1. Then changes can be made with migrations, and the portal can see when someone changes it another way.</p>
      </StateCard>
      {take.isError && <Refusal error={take.error} onSettings={onSettings} />}
      {take.data?.adopted === false && <InTheWay answer={take.data} />}
      {asked && <TakeOverQuestion schema={schema.name} onClose={() => setAsked(false)} onTake={run} />}
    </>
  );
}
