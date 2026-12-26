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

const NOTHING = "The database was not changed.";

/** Why the server refused, and what would make it possible. */
export function sayRefused(error: unknown): { text: string; settings: boolean } {
  const { message = "", status = 0 } = error as { message?: string; status?: number };
  if (/read[ _-]?only/i.test(message)) return { settings: true, text: `This connection is read-only. Turn off “Read-only” in the settings first. ${NOTHING}` };
  if (/create ?db|create databases?/i.test(message)) return { settings: true, text: `This requires a temporary test database, and the user of this connection cannot create databases. Give the user the CREATEDB permission, or set another database server for tests in the settings. ${NOTHING}` };
  if (status >= 500 || status === 0) return { settings: false, text: `The database did not respond. ${NOTHING}` };
  return { settings: false, text: `${said(error)} ${NOTHING}` };
}

/** What stands in the way: things a migration cannot hold, or a result that is not the same. */
function InTheWay({ answer: { unsupported, differences } }: { answer: TakenOver }) {
  const things = unsupported ?? [];
  const not = differences ?? [];
  if (things.length > 0) {
    return (
      <Part title="The schema could not be imported">
        <p>The schema contains {plural(things.length, "object")} that cannot be saved as a migration. {NOTHING}</p>
        <ul aria-label="Unsupported objects">{things.map((u) => <li key={`${u.kind}/${u.name}`} className="grid border-b py-2 last:border-b-0"><span className="text-xs text-muted-foreground">{kindWord(u.kind)}</span><code className="text-code wrap-anywhere">{u.name}</code></li>)}</ul>
        <p>Remove {things.length === 1 ? "it" : "them"} from the database, or continue without migrations.</p>
      </Part>
    );
  }
  return (
    <Part title="The schema could not be imported">
      <p>In a test, the schema created from the migration had {plural(not.length, "difference")}. {NOTHING}</p>
      <ul aria-label="Differences">{not.map((d) => <DifferenceItem key={`${d.kind}/${d.object}`} difference={d} />)}</ul>
      <p className="text-xs text-muted-foreground">{DIFFERENT[2].text}</p>
    </Part>
  );
}

function TakeOverQuestion({ schema, onClose, onTake }: { schema: string; onClose: () => void; onTake: () => void }) {
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => !open && onClose()}
      title={`Import the schema ${schema}?`}
      description={
        <div className="grid gap-2">
          <p>The current structure is saved as migration 1 and marked as applied. Tables and data are not changed.</p>
          <p>The portal first creates the schema from this migration in a test database. If there are differences, the schema is not imported.</p>
          <p><b>This cannot be undone here.</b></p>
        </div>
      }
      confirmLabel="Import schema"
      onConfirm={onTake}
    />
  );
}

function Refusal({ error, onSettings }: { error: unknown; onSettings: () => void }) {
  const { text, settings } = sayRefused(error);
  return <Note tone="error" title="The schema could not be imported."><p>{text}</p>{settings && <Button variant="outline" className="mt-2" onClick={onSettings}>Open settings</Button>}</Note>;
}

/** A schema that was made another way than with migrations. */
export function TakeOver({ name, schema, onSettings }: { name: string; schema: SchemaRow; onSettings: () => void }) {
  const [asked, setAsked] = useState(false);
  const take = useTakeOver(name, schema.name);
  const run = () => {
    setAsked(false);
    take.mutate(undefined, { onSuccess: ({ adopted }) => adopted && toast({ text: "The schema was imported. Its structure is saved as migration 1." }) });
  };
  const act = take.isError || take.data ? "Try again…" : "Import schema…";
  return (
    <>
      <StateCard tone="info" title="This schema has no migrations" actions={<Button disabled={take.isPending} onClick={() => setAsked(true)}>{take.isPending ? "Importing…" : act}</Button>}>
        <p>Its {plural(schema.tables, "table was", "tables were")} created outside the portal. When you import the schema, its structure is saved as migration 1. You can then change it with migrations, and the portal detects other changes.</p>
      </StateCard>
      {take.isError && <Refusal error={take.error} onSettings={onSettings} />}
      {take.data?.adopted === false && <InTheWay answer={take.data} />}
      {asked && <TakeOverQuestion schema={schema.name} onClose={() => setAsked(false)} onTake={run} />}
    </>
  );
}
