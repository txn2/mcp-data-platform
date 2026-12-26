import { useQuery } from "@tanstack/react-query";
import { Database, Table2 } from "lucide-react";

import { useConnectionsOfKind } from "@/api/admin/hooks/connectionList";
import { tryRequest, useDatabaseTables, type DatabaseTable } from "@/api/admin/hooks/webhookEditor";
import type { WebhookPostgres } from "@/api/admin/types";
import { Button } from "@/components/ui/button";
import { RadioField, type Option } from "@/components/ui/choice-field";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { capital } from "@/lib/scheduleWords";
import { SIZE, sayQuantity } from "@/lib/quantity";
import { inBase } from "@/lib/inApp";
import type { PickItem, PickSource } from "@/lib/picker";
import { plural } from "@/lib/values";
import { useSourceEditor } from "./context";
import { configOf, type Draft } from "./draft";
import { databaseExample } from "./example";
import { EventsSeen } from "./ExampleCard";
import { Card, LinesField, useNumbers } from "./parts";

const Elsewhere = ({ to, children }: { to: string; children: string }) => <Button asChild variant="link" wrap className="px-0"><a href={inBase(to)} target="_blank" rel="noreferrer">{children}</a></Button>;

function DatabaseField() {
  const { draft, postgres } = useSourceEditor();
  const { data, isPending, isError, refetch } = useConnectionsOfKind("appdb");
  const chosen = draft.config.postgres?.connection ?? "";
  const items = data?.map((c): PickItem => ({ id: c.name, name: c.name, detail: c.description?.split("\n")[0] || undefined, icon: Database }));
  const source: PickSource = { word: ["database", "databases"], placeholder: "Search databases", items, loading: isPending, failed: isError, onRetry: () => void refetch() };
  return (
    <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-2">
      <PickOneField
        label="Database of the application" required missing="Choose the database." source={source} value={chosen || null} known={chosen ? [{ id: chosen, name: chosen, icon: Database }] : []}
        // Another database has other tables. The channels are typed, so they stay.
        onChange={(connection) => postgres({ connection: connection ?? "", table: undefined })}
      />
      {data?.length === 0 && <Note tone="warn" title="There is no application database yet.">Add a connection to one first.<div><Elsewhere to="/admin/connections/new?kind=appdb">Add a connection in a new tab</Elsewhere></div></Note>}
    </div>
  );
}

const waits = ({ waiting }: DatabaseTable) => (waiting?.rows ? `. ${waiting.more ? "More than " : ""}${plural(waiting.rows, "row")} ${waiting.rows === 1 ? "waits" : "wait"}` : "");
const tableItem = (t: DatabaseTable): PickItem => ({ id: t.name, name: t.name, detail: t.outbox ? `An outbox${waits(t)}` : undefined, icon: Table2, reason: t.usable ? undefined : capital(t.why ?? "The portal cannot read it") });

/** What taking the events does to the table that they are in. */
function Emptied({ table }: { table: string }) {
  const most = useNumbers()("postgres", "max_payload_bytes").value;
  return (
    <Note tone="warn" title={`The portal deletes each row of ${table} after it has taken it.`}>
      Other programs should not rely on these rows.{most !== null && ` A row over ${sayQuantity(most, SIZE)} is deleted without being stored.`}
    </Note>
  );
}

const NoTables = ({ error, onRetry }: { error: Error; onRetry: () => void }) => (
  <Note tone="error" title="The tables could not be read.">
    {error.name === "ApiError" ? error.message : "Your network connection dropped."}
    <div><Button type="button" variant="link" className="px-0" onClick={onRetry}>Try again</Button></div>
  </Note>
);

const known = (table: string, all?: DatabaseTable[]): PickItem[] => {
  const now = all?.find((t) => t.name === table);
  return table ? [now ? tableItem(now) : { id: table, name: table, icon: Table2 }] : [];
};

function TableField({ connection }: { connection: string }) {
  const { draft, postgres } = useSourceEditor();
  const table = draft.config.postgres?.table ?? "";
  const { data, isPending, isError, error, refetch } = useDatabaseTables(connection);
  const useless = data?.items.some((t) => t.name === table && !t.usable);
  const source: PickSource = { word: ["table", "tables"], placeholder: "Search tables", items: data?.items.map(tableItem), loading: isPending, failed: isError, onRetry: () => void refetch() };
  return (
    <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-2">
      <PickOneField
        label="Table" required missing="Choose the table." source={source} value={table || null} known={known(table, data?.items)}
        error={useless ? "This table cannot be used. Choose another one." : undefined} onChange={(t) => postgres({ table: t ?? undefined })}
      />
      {isError && <NoTables error={error} onRetry={() => void refetch()} />}
      {table && <Emptied table={table} />}
      <p className="text-xs text-muted-foreground">No outbox in the list? A change to the database adds one. <Elsewhere to={`/admin/connections/appdb/${encodeURIComponent(connection)}/migrations`}>Have an outbox added to this database</Elsewhere></p>
    </div>
  );
}

const MODES: Option<WebhookPostgres["mode"]>[] = [
  { value: "outbox", label: "From a table (an outbox)", help: "The events wait in the table until the portal takes them. The portal then deletes these rows." },
  { value: "notify", label: "From notifications of the database", help: "Quick to set up. What is sent while the portal does not listen, for example during a restart, is lost." },
];
const LONGEST = 63;
const wrongChannel = (name: string) => (name === "" ? "Type a channel." : new TextEncoder().encode(name).length > LONGEST ? `A channel can have up to ${LONGEST} characters.` : "");

/** The application's database, and how its events get here (#3493). */
export function DatabaseCard() {
  const { draft, postgres } = useSourceEditor();
  const { mode = "outbox", connection, channels } = draft.config.postgres ?? {};
  return (
    <Card title="Database">
      <DatabaseField />
      <RadioField label="How do the events get here?" required options={MODES} value={mode} onChange={(next) => postgres({ mode: next, table: undefined, channels: undefined })} />
      {mode === "outbox" && connection && <TableField connection={connection} />}
      {mode === "notify" && <LinesField label="Channels" word={["channel", "channels"]} example="orders" missing="Type at least one channel." max={20} help="The names that the application uses with NOTIFY. Up to 20." wrong={wrongChannel} value={channels ?? []} onChange={(next) => postgres({ channels: next })} />}
    </Card>
  );
}

const LOOKS = {
  notify: { what: "What a notification looks like. What is in payload is up to the application.", one: "notification", id: "Given by the portal" },
  outbox: { what: "What a row of an outbox looks like. What is in row is up to the application.", one: "row", id: "outbox-48210" },
};

/** What an event looks like with the fields that are chosen. */
export function DatabaseExampleCard() {
  const { draft } = useSourceEditor();
  return draft.config.postgres?.connection ? <ExampleOf mode={draft.config.postgres.mode ?? "outbox"} draft={draft} /> : null;
}

function ExampleOf({ mode, draft }: { mode: WebhookPostgres["mode"]; draft: Draft }) {
  const words = LOOKS[mode];
  const { split, event_id_path, event_type_path, key_path } = configOf(draft);
  const example = JSON.stringify(databaseExample(mode), null, 2);
  const body = { request: example, auth: { mode: "header_token" as const, header: "X-Token" }, config: { split, event_id_path, event_type_path, key_path } };
  const { data } = useQuery({ queryKey: ["webhook-try", JSON.stringify(body)], queryFn: ({ signal }) => tryRequest(body, signal), retry: false });
  const events = data?.events ?? [];
  return (
    <Card title="Example">
      <div className="grid grid-cols-[minmax(0,1fr)] gap-2.5">
        <p className="text-xs text-muted-foreground">{words.what}</p>
        <pre tabIndex={0} aria-label="Example event" className="max-h-72 overflow-auto rounded-md border bg-background p-2.5 font-mono text-code">{example}</pre>
        {data && events.length > 0 && (split
          ? <EventsSeen events={events} total={data.total} title={`This ${words.one} holds ${plural(data.total, "event")}`} noId="Made from the row and its place in the list" />
          : <EventsSeen events={events} total={data.total} title="An event looks like this" noId={words.id} />)}
      </div>
    </Card>
  );
}
