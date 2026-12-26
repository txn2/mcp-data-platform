import type { ReactNode } from "react";
import { RefreshCw, Upload } from "lucide-react";

import type { ListedConnection } from "@/api/admin/hooks/connectionList";
import { useConnectionSettings } from "@/api/admin/hooks/connectionPage";
import type { SchemaState } from "@/api/admin/hooks/connectionSchema";
import { useName } from "@/api/portal/hooks/names";
import { SectionCard } from "@/components/patterns/SectionCard";
import { FactRow, FactRows } from "@/components/reading/FactCard";
import { Button } from "@/components/ui/button";
import { Note, SupportDetails } from "@/components/ui/say";
import { Status } from "@/components/ui/status";
import { When } from "@/components/ui/values";
import { plural } from "@/lib/values";
import { InnerLink } from "../InnerLink";
import { holdsOne, isCalm, sayProblem } from "./words";

interface Props {
  connection: ListedConnection;
  schema: SchemaState;
  reading: boolean;
  onRead: () => void;
  onUpload: () => void;
  go: (path: string) => void;
}

function toneOf(s: SchemaState): "plain" | "warn" | "error" {
  if (isCalm(s)) return "plain";
  return holdsOne(s) ? "warn" : "error";
}

/** Why the last try to read it failed. */
function Problem({ schema: s }: { schema: SchemaState }) {
  if (!s.error && !s.error_kind) return null;
  return (
    <div className="grid gap-1.5">
      <Note tone={toneOf(s)} title={holdsOne(s) ? "The last try to read the schema failed." : "The portal could not read the schema."}>{sayProblem(s)}</Note>
      {s.error && <SupportDetails text={s.error} />}
    </div>
  );
}

const catalogOf = (id: string) => `/admin/api-catalogs/${encodeURIComponent(id)}`;

function WhereFrom({ schema: s, go }: Pick<Props, "schema" | "go">) {
  const name = useName(s.uploaded_by ?? "");
  if (s.source === "catalog") return s.catalog_id ? <>The API catalog <InnerLink inText to={catalogOf(s.catalog_id)} go={go}>{s.catalog_id}</InnerLink></> : <>An API catalog</>;
  if (s.source === "upload") return <>Uploaded{s.uploaded_by && `, by ${name}`}</>;
  return <>From the API</>;
}

function Facts({ connection, schema: s, go }: Pick<Props, "connection" | "schema" | "go">) {
  const config = useConnectionSettings(connection).data?.config;
  return (
    <FactRows>
      <FactRow label="Where it comes from"><WhereFrom schema={s} go={go} /></FactRow>
      <FactRow label="Read">{s.fetched_at ? <When at={s.fetched_at} /> : "When the server started"}</FactRow>
      <FactRow label="Operations">{plural(s.operation_count, "operation")}. {plural(s.changes, "of them changes", "of them change")} data</FactRow>
      {config && <FactRow label="Calls that do not fit it">{config.schema_validation === "warn" ? "Are sent, with a warning in the answer" : "Are refused before they are sent"}</FactRow>}
    </FactRows>
  );
}

function sayRead(s: SchemaState): string {
  if (s.catalog_id) return "Read it from the catalog again";
  return holdsOne(s) || s.error_kind ? "Read it again" : "Read it now";
}

function Actions(props: Props) {
  if (props.schema.can_change) return <MakeCurrent {...props} />;
  return <Note title="This portal has no database, so the schema cannot be read again or uploaded here.">The portal reads it when the server starts.</Note>;
}

function MakeCurrent({ schema: s, reading, onRead, onUpload, go }: Props) {
  const none = !holdsOne(s);
  // Reading again does not help with an API that does not give its schema.
  const upload = none && s.error_kind === "not_given";
  const catalog = s.catalog_id;
  return (
    <div className="flex flex-wrap gap-2">
      <Button type="button" variant={none && !upload ? "default" : "outline"} busy={reading && "Reading…"} onClick={onRead}><RefreshCw aria-hidden />{sayRead(s)}</Button>
      {catalog
        ? <Button type="button" variant="outline" onClick={() => go(catalogOf(catalog))}>Open the catalog</Button>
        : <Button type="button" variant={upload ? "default" : "outline"} disabled={reading} onClick={onUpload}><Upload aria-hidden />Upload a schema…</Button>}
    </div>
  );
}

const WHEN: Record<NonNullable<SchemaState["source"]>, (own: boolean) => ReactNode> = {
  catalog: () => "To change the schema, change it in the catalog. All connections with this catalog then use the new one.",
  upload: (own) => `“Read it again” replaces the uploaded schema if the API gives out its own. The same happens when someone ${own ? "saves the settings of this connection or " : ""}signs in.`,
  introspection: (own) => `Read it again when the API has changed. The portal also reads it when ${own ? "someone saves the settings or signs in" : "someone signs in"}.`,
};

/** Where the schema comes from and how old it is, or what it means that there is none. */
export function SchemaCard(props: Props) {
  const { connection, schema: s } = props;
  return (
    <SectionCard title="Schema">
      <div className="grid gap-3">
        {holdsOne(s) ? <><Problem schema={s} /><Facts {...props} /></> : (
          <>
            <p className="font-semibold"><Status tone="bad" word="Assistants cannot use this connection yet" /></p>
            <p>The portal has no schema of this API. The schema is the list of what the API can do. Until the portal has it, every call is refused.</p>
            <Problem schema={s} />
            {!s.error_kind && !s.error && !props.reading && <p>The portal has not read it yet.</p>}
          </>
        )}
        <Actions {...props} />
        {holdsOne(s) && s.can_change && s.source && <p className="text-muted-foreground">{WHEN[s.source](connection.can_change)}</p>}
      </div>
    </SectionCard>
  );
}
