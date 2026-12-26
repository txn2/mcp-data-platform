import { useState } from "react";

import { useConnectionSettings } from "@/api/admin/hooks/connectionPage";
import { useMigrations, useSchemas, useTry, type MigrationReport, type SchemaRow } from "@/api/appdb/migrations";
import { useApplications } from "@/api/portal/hooks/applications";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Part } from "./Part";
import { Button } from "@/components/ui/button";
import { ListField } from "@/components/ui/choice-field";
import { PickOneField } from "@/components/ui/picker";
import { Loading, NotLoaded, Say } from "@/components/ui/say";
import { sayCount } from "@/lib/values";
import { Few } from "@/pages/connections/parts";
import { pageOf } from "@/pages/connections/words";
import type { DatabaseProps } from "./Health";
import { DifferencesCard } from "./migrations/Differences";
import { GiveSchemaSheet } from "./migrations/GiveSchemaSheet";
import { HistoryCard, MigrationsCard } from "./migrations/Lists";
import { appliedOf, isAre, needsDecision, sayWhere, waitingOf } from "./migrations/story";
import { TakeOver } from "./migrations/TakeOver";
import { Top } from "./migrations/Top";
import { TriedCard } from "./migrations/Tried";
import { said } from "./words";

type Props = DatabaseProps;

/** More than this are searched, not read through. */
const SHOWN = 8;
const FEW = 4;

function SchemaPicker({ schemas, value, onChange }: { schemas: SchemaRow[]; value: string; onChange: (name: string) => void }) {
  if (schemas.length === 1) return <p><span className="text-muted-foreground">Schema</span> <b className="wrap-anywhere">{value}</b></p>;
  if (schemas.length <= SHOWN) return <ListField label="Schema" required value={value} onChange={onChange} options={schemas.map((s) => ({ value: s.name, label: s.name, help: sayWhere(s) }))} className="max-w-100" />;
  return (
    <PickOneField
      label="Schema"
      required
      className="max-w-100"
      value={value}
      onChange={(id) => id && onChange(id)}
      source={{ word: ["schema", "schemas"], placeholder: "Search schemas", items: schemas.map((s) => ({ id: s.name, name: s.name, detail: sayWhere(s) })) }}
    />
  );
}

/** Schemas that cannot be changed with migrations yet. */
function OthersCard({ schemas, onChoose }: { schemas: SchemaRow[]; onChoose: (name: string) => void }) {
  if (schemas.length === 0) return null;
  return (
    <Part title="Other schemas without an application or migrations">
      <Few items={schemas} few={FEW} label="Other schemas without an application or migrations" idOf={(s) => s.name}>
        {(s) => (
          <li className="border-b py-1.5 last:border-b-0">
            <Button variant="link" wrap className="-ml-1 px-1 text-left" onClick={() => onChoose(s.name)}><code className="text-code wrap-anywhere">{s.name}</code></Button>
            <span className="block text-muted-foreground">{s.migrations ? `${sayWhere(s)}. New migrations are rejected.` : "No migrations. This schema was created outside the portal."}</span>
          </li>
        )}
      </Few>
    </Part>
  );
}

function TryQuestion({ count, onClose, onTry }: { count: number; onClose: () => void; onTry: () => void }) {
  const them = isAre(count, "it", "them");
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => !open && onClose()}
      title={count === 1 ? "Test the pending migration?" : `Test the ${sayCount(count)} pending migrations?`}
      description={<p>The portal runs {them} in the real database and then rolls everything back. <b>During the test, the changed tables can be locked,</b> and applications that use them may have to wait.</p>}
      confirmLabel={`Test ${them}`}
      onConfirm={() => { onClose(); onTry(); }}
    />
  );
}

function Whole({ connection, go, asked, onAsk, schema, schemas, report }: Props & { schema: SchemaRow; schemas: SchemaRow[]; report: MigrationReport }) {
  const { name } = connection;
  const [question, setQuestion] = useState<"try" | "give" | null>(null);
  const trial = useTry(name, schema.name);
  const readOnly = useConnectionSettings(connection).data?.config.read_only === true;
  const application = useApplications().data?.find((a) => a.id === schema.application?.id);
  const waiting = waitingOf(report);
  const version = Number(asked.get("version")) || null;
  const opened = { version, set: (v: number | null) => onAsk({ version: v === null ? undefined : String(v) }) };
  const onSettings = () => go(pageOf(connection, "settings"));
  const close = () => setQuestion(null);
  return (
    <>
      <Top
        {...{ schema, report, application, readOnly, onSettings, go }}
        trying={trial.isPending}
        onTry={() => setQuestion("try")}
        onAdd={() => setQuestion("give")}
        onShow={(v) => { opened.set(v); requestAnimationFrame(() => document.getElementById(`migration-${v}`)?.scrollIntoView({ block: "center" })); }}
      />
      {!trial.isPending && <TriedCard answer={trial.data} error={trial.error} waiting={waiting} onHide={trial.reset} />}
      <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] items-start gap-3 lg:grid-cols-[minmax(0,7fr)_minmax(0,5fr)]">
        <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-3">
          <MigrationsCard title="Pending" migrations={waiting} opened={opened} />
          <MigrationsCard title="Applied" migrations={appliedOf(report)} opened={opened} />
        </div>
        <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-3">
          {schema.exists && <DifferencesCard key={schema.name} name={name} schema={schema.name} onSettings={onSettings} />}
          <HistoryCard events={report.events ?? []} migrations={report.migrations ?? []} />
          <OthersCard schemas={schemas.filter((s) => s.name !== schema.name && needsDecision(s))} onChoose={(s) => onAsk({ schema: s, version: undefined })} />
        </div>
      </div>
      {question === "try" && <TryQuestion count={waiting.length} onClose={close} onTry={() => trial.mutate()} />}
      {question === "give" && <GiveSchemaSheet name={name} schema={schema.name} onClose={close} />}
    </>
  );
}

function OneSchema(props: Props & { schema: SchemaRow; schemas: SchemaRow[] }) {
  const { connection, schema, schemas, go, onAsk } = props;
  const none = schema.migrations === 0;
  const report = useMigrations(connection.name, none ? undefined : schema.name);
  if (none && schema.tables > 0) {
    return (
      <>
        <TakeOver key={schema.name} name={connection.name} schema={schema} onSettings={() => go(pageOf(connection, "settings"))} />
        <OthersCard schemas={schemas.filter((s) => s.name !== schema.name && needsDecision(s))} onChoose={(s) => onAsk({ schema: s, version: undefined })} />
      </>
    );
  }
  if (none) return <Part title="No migrations yet"><p>A migration is a numbered change to the structure of a database, such as a new table. Assistants create migrations when they build an application. They are applied when the application is released.</p></Part>;
  if (report.data) return <Whole {...props} report={report.data} />;
  return report.isError ? <Failed error={report.error} onAgain={() => void report.refetch()} /> : <Loading label="Loading migrations" />;
}

const statusOf = (error: unknown) => (error as { status?: number } | null)?.status;

function Failed({ error, onAgain }: { error: unknown; onAgain: () => void }) {
  if (statusOf(error) === 404) return <Say title="Migrations are not available on this server">Migrations require a database for the portal itself, and this server has none.</Say>;
  return <NotLoaded what="The migrations" still={`${statusOf(error) === 503 ? "The database did not respond." : said(error)} Applications that use it may also be affected.`} onRetry={onAgain} />;
}

/** The schema of the address, else the first that an application uses. */
export function schemaOf(schemas: SchemaRow[], asked: string | null): SchemaRow | undefined {
  return schemas.find((s) => s.name === asked) ?? schemas.find((s) => s.application && s.migrations > 0) ?? schemas.find((s) => s.migrations > 0) ?? schemas[0];
}

/** Which changes of the structure are in the database, which wait, and what was changed another way (#3468). */
export function Migrations(props: Props) {
  const { connection, asked, onAsk } = props;
  const schemas = useSchemas(connection.name);
  if (!schemas.data) return schemas.isError ? <Failed error={schemas.error} onAgain={() => void schemas.refetch()} /> : <Loading label="Loading migrations" />;
  const schema = schemaOf(schemas.data, asked.get("schema"));
  if (!schema) return <Part title="No migrations yet"><p>The database has no schemas yet.</p></Part>;
  return (
    <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-3">
      <SchemaPicker schemas={schemas.data} value={schema.name} onChange={(name) => onAsk({ schema: name, version: undefined })} />
      <OneSchema key={schema.name} {...props} schema={schema} schemas={schemas.data} />
    </div>
  );
}
