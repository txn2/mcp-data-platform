import { type ReactNode } from "react";

import type { AppRow } from "@/api/applications/list";
import type { Migration, MigrationReport, SchemaRow } from "@/api/appdb/migrations";
import { Part } from "../Part";
import { Button } from "@/components/ui/button";
import { sayCount, sayDate, sayWhen } from "@/lib/values";
import { pageOf as applicationOf } from "@/pages/applications/words";
import { StateCard } from "../StateCard";
import { listed } from "../words";
import { appliedOf, failureOf, isAre, RECORD, sayMigrations, waitingOf, whyFailed } from "./story";

interface Props {
  schema: SchemaRow;
  report: MigrationReport;
  /** The application of the schema, with its environments in their order. */
  application?: AppRow;
  readOnly: boolean;
  trying: boolean;
  onTry: () => void;
  onShow: (version: number) => void;
  onAdd: () => void;
  onSettings: () => void;
  go: (path: string) => void;
}

const appliedOn = ({ applied_at: at }: Migration) => (at ? `, applied on ${sayDate(new Date(at))}` : "");

/** What puts the waiting migrations into this schema: a release, or bringing one to an environment. */
export function sayHowApplied({ application }: SchemaRow, row: AppRow | undefined, waiting: number): string {
  const name = `“${application?.name}”`;
  const own = application?.environments ?? [];
  const all = row?.environments ?? [];
  const promoted = own.length > 0 && all.length > 1 && !own.includes(all[0]!.name);
  if (!promoted) return `The next release of the application ${name} applies ${isAre(waiting, "it", "them")}.`;
  return `${isAre(waiting, "It is", "They are")} applied to this schema when a release of the application ${name} is promoted to ${listed(own)}.`;
}

/** What people can do when the record in the database and the portal do not agree. */
function WhatToDo({ fix, restore }: { fix: string; restore: boolean }) {
  return (
    <Part title="Solution">
      <ul className="ml-4 list-disc">
        {restore && <li>After a restore from backup: restore the database of the portal and this database to the same point in time. <b>All newer data in both databases is lost.</b></li>}
        <li>{fix}</li>
      </ul>
      <p className="wrap-anywhere">Applied migrations are recorded in the table <code className="text-code">mcp_schema.migrations</code> in this database.</p>
      <p className="text-muted-foreground">The portal cannot do this automatically.</p>
    </Part>
  );
}

function RecordProblemCard({ report, onShow }: Props) {
  const { version, kind } = report.drift![0]!;
  const { title, text, fix, restore } = RECORD[kind];
  const its = report.migrations?.find((m) => m.version === version);
  return (
    <>
      <StateCard tone="bad" title={title(version)} actions={its && <Button variant="outline" onClick={() => onShow(version)}>View migration {version}</Button>}>
        <p>{text(its?.name ?? "", version, report.current_version)}</p>
      </StateCard>
      <WhatToDo fix={fix} restore={restore} />
    </>
  );
}

const Trying = ({ trying, disabled, onTry, main = false }: { trying: boolean; disabled?: boolean; onTry: () => void; main?: boolean }) => (
  <Button variant={main ? "default" : "outline"} disabled={trying || disabled} onClick={onTry}>{trying ? "Testing…" : "Test now…"}</Button>
);

function Failed({ failure: { migration, event }, props, open }: { failure: NonNullable<ReturnType<typeof failureOf>>; props: Props; open: ReactNode }) {
  const { version, name, transactional } = migration;
  return (
    <StateCard tone="bad" title={`Migration ${version} failed ${sayWhen(new Date(event.at))}`} actions={<><Trying main trying={props.trying} disabled={props.readOnly} onTry={props.onTry} />{open}</>}>
      <p>“{name}” could not be applied{transactional ? ", and the database was not changed" : ". It runs outside a transaction, so some of its changes may remain"}. {whyFailed(event.detail)} It is applied again with the next release or promotion.</p>
    </StateCard>
  );
}

function Waiting({ props, open }: { props: Props; open: (main: boolean) => ReactNode }) {
  const { schema, report, application, readOnly, trying, onTry, onSettings } = props;
  const n = waitingOf(report).length;
  if (readOnly) {
    return (
      <StateCard tone="bad" title={`${sayMigrations(n)} cannot be applied`} actions={<><Button onClick={onSettings}>Open settings</Button>{open(false)}</>}>
        <p>This connection is read-only. Releases and promotions that need {isAre(n, "this migration", "these migrations")} fail, and {isAre(n, "it", "they")} cannot be tested here. Turn off “Read-only” in the settings first.</p>
      </StateCard>
    );
  }
  return (
    <StateCard tone="wait" title={`${sayMigrations(n)} ${isAre(n, "waits", "wait")}`} actions={<>{open(true)}<Trying trying={trying} onTry={onTry} /></>}>
      <p>{sayHowApplied(schema, application, n)} {appliedOf(report).length ? `${isAre(n, "It is", "They are")} not applied to the database yet.` : "No migrations have been applied yet."}</p>
    </StateCard>
  );
}

/** How the structure of the schema stands, and what brings it up to date. */
export function Top(props: Props) {
  const { schema, report, go, onAdd } = props;
  const app = schema.application;
  if (report.drift?.length) return <RecordProblemCard {...props} />;
  if (!app) {
    return (
      <StateCard tone="warn" title="This schema is not assigned to an application" actions={<Button onClick={onAdd}>Add to an application…</Button>}>
        <p>New migrations are rejected until the schema is assigned to an application. Applied migrations are not affected.</p>
      </StateCard>
    );
  }
  const open = (main: boolean) => <Button variant={main ? "default" : "outline"} aria-label={`Open application ${app.name}`} onClick={() => go(applicationOf(app.id))}>Open application</Button>;
  const failure = failureOf(report);
  if (failure) return <Failed failure={failure} props={props} open={open(false)} />;
  if (waitingOf(report).length > 0) return <Waiting props={props} open={open} />;
  const [last] = appliedOf(report);
  const used = listed(app.environments ?? []);
  return (
    <StateCard tone="ok" title="All migrations are applied" actions={open(false)}>
      <p>The structure of this schema is at version {sayCount(report.current_version)}{last && appliedOn(last)}. Application: “{app.name}”{used && `, used in ${used}`}.</p>
    </StateCard>
  );
}
