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
        label="Application database" required missing="Choose a database." source={source} value={chosen || null} known={chosen ? [{ id: chosen, name: chosen, icon: Database }] : []}
        // Another database has other tables. The channels are typed, so they stay.
        onChange={(connection) => postgres({ connection: connection ?? "", table: undefined })}
      />
      {data?.length === 0 && <Note tone="warn" title="No application databases yet.">Add a database connection first.<div><Elsewhere to="/admin/connections/new?kind=appdb">Add connection in a new tab</Elsewhere></div></Note>}
    </div>
  );
}

const waits = ({ waiting }: DatabaseTable) => (waiting?.rows ? `. ${waiting.more ? "More than " : ""}${plural(waiting.rows, "row")} ${waiting.rows === 1 ? "waits" : "wait"}` : "");
const tableItem = (t: DatabaseTable): PickItem => ({ id: t.name, name: t.name, detail: t.outbox ? `Outbox${waits(t)}` : undefined, icon: Table2, reason: t.usable ? undefined : capital(t.why ?? "The portal cannot read this table") });

/** What taking the events does to the table that they are in. */
function Emptied({ table }: { table: string }) {
  const most = useNumbers()("postgres", "max_payload_bytes").value;
  return (
    <Note tone="warn" title={`The portal deletes each row of ${table} after it is stored.`}>
      Other programs must not depend on these rows.{most !== null && ` Rows larger than ${sayQuantity(most, SIZE)} are deleted without being stored.`}
    </Note>
  );
}

const NoTables = ({ error, onRetry }: { error: Error; onRetry: () => void }) => (
  <Note tone="error" title="The tables could not be loaded.">
    {error.name === "ApiError" ? error.message : "Check your network connection."}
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
        label="Table" required missing="Choose a table." source={source} value={table || null} known={known(table, data?.items)}
        error={useless ? "This table cannot be used. Choose another table." : undefined} onChange={(t) => postgres({ table: t ?? undefined })}
      />
      {isError && <NoTables error={error} onRetry={() => void refetch()} />}
      {table && <Emptied table={table} />}
      <p className="text-xs text-muted-foreground">If no outbox is listed, you can add one with a change to the database. <Elsewhere to={`/admin/connections/appdb/${encodeURIComponent(connection)}/migrations`}>Add an outbox to this database</Elsewhere></p>
    </div>
  );
}

const MODES: Option<WebhookPostgres["mode"]>[] = [
  { value: "outbox", label: "From a table (outbox)", help: "Events wait in the table until the portal stores them. The portal then deletes the rows." },
  { value: "notify", label: "From database notifications", help: "Quick to set up. Notifications sent while the portal is not connected, for example during a restart, are lost." },
];
const LONGEST = 63;
const wrongChannel = (name: string) => (name === "" ? "Enter a channel." : new TextEncoder().encode(name).length > LONGEST ? `A channel can have up to ${LONGEST} characters.` : "");

/** The application's database, and how its events get here (#3493). */
export function DatabaseCard() {
  const { draft, postgres } = useSourceEditor();
  const { mode = "outbox", connection, channels } = draft.config.postgres ?? {};
  return (
    <Card title="Database">
      <DatabaseField />
      <RadioField label="Method" required options={MODES} value={mode} onChange={(next) => postgres({ mode: next, table: undefined, channels: undefined })} />
      {mode === "outbox" && connection && <TableField connection={connection} />}
      {mode === "notify" && <LinesField label="Channels" word={["channel", "channels"]} example="orders" missing="Enter at least one channel." max={20} help="The channel names that the application uses with NOTIFY. Up to 20." wrong={wrongChannel} value={channels ?? []} onChange={(next) => postgres({ channels: next })} />}
    </Card>
  );
}

const LOOKS = {
  notify: { what: "Format of a notification. The application defines the content of payload.", one: "notification", id: "Assigned by the portal" },
  outbox: { what: "Format of an outbox row. The application defines the content of row.", one: "row", id: "outbox-48210" },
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
          ? <EventsSeen events={events} total={data.total} title={`This ${words.one} contains ${plural(data.total, "event")}`} noId="Created from the row and its position in the list" />
          : <EventsSeen events={events} total={data.total} title="Example event" noId={words.id} />)}
      </div>
    </Card>
  );
}
