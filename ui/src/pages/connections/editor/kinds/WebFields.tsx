import { useState } from "react";

import { useDescriptionToCatalog } from "@/api/admin/hooks/connectionEditor";
import { Button } from "@/components/ui/button";
import { CheckField, RadioField } from "@/components/ui/choice-field";
import { FormFold } from "@/components/ui/form-fold";
import { Rows } from "@/components/ui/rows";
import { Note } from "@/components/ui/say";
import { filled, textOf as cellOf, type Row, type RowColumn } from "@/lib/rows";
import { toast } from "@/lib/toast";
import { AuthFields } from "../auth/AuthFields";
import { wrongAddress } from "../auth/checks";
import { textOf } from "../config";
import { useEditor } from "../context";
import { Group, LengthOf, NumberOf, SizeOf, TextOf, YesOf } from "../fields";
import { CatalogField } from "./CatalogField";
import { HeaderFields } from "./HeaderFields";
import { wrongOtherHost } from "./otherHosts";

const HOUR = 3600;
const KB = 1024;
const MB = KB ** 2;

const Connect = () => <LengthOf k="connect_timeout" label="Longest wait for a connection" units={["s", "m"]} min={1} max={HOUR} example="10 seconds" help="If empty, 10 seconds." />;
const Call = ({ label = "Longest call" }: { label?: string }) => <LengthOf k="call_timeout" label={label} units={["s", "m"]} min={1} max={HOUR} example="60 seconds" help="If empty, 60 seconds." />;
const Answer = () => <SizeOf k="max_response_bytes" label="Largest answer" units={["KB", "MB", "GB"]} min={KB} max={2 * KB ** 3} example="10 MB" help="If empty, 10 MB. A larger answer is refused, not cut." />;
const AtOnce = () => <NumberOf k="max_concurrent_calls" label="Calls at the same time" min={1} max={32} help="From 1 to 32. If empty, no limit. It counts for all servers of the portal together. A call above it waits, and the wait is part of its longest time." />;

/** The sign-in belongs to the address. After a change, somebody has to sign in again. */
function SignInAgain() {
  const { connection, way, moved } = useEditor();
  const signedIn = connection?.sign_in && connection.sign_in.state !== "never";
  if (way !== "person" || !moved || !signedIn) return null;
  return <Note tone="warn" title="Someone has to sign in again after you save.">The sign-in belongs to the old address.</Note>;
}

/** The tools of another server (#3475). */
export function McpFields() {
  return (
    <Group>
      <TextOf k="endpoint" label="Address" required max={300} missing="Type the address of the server, such as https://tools.example.com/mcp." help="The page of the server for developers calls it the server URL or the MCP endpoint." check={wrongAddress} />
      <SignInAgain />
      <AuthFields />
      <FormFold label="Time limits"><Connect /><Call label="Longest call of a tool" /></FormFold>
    </Group>
  );
}

function SchemaFields() {
  const { config, set } = useEditor();
  const [from, setFrom] = useState(textOf(config, "catalog_id") ? "catalog" : "api");
  return (
    <Group title="The schema">
      <RadioField
        label="It comes from" value={from} onChange={(v) => { setFrom(v); if (v === "api") set({ catalog_id: undefined }); }}
        options={[
          { value: "api", label: "The API itself", help: "The portal asks it for its schema." },
          { value: "catalog", label: "An API catalog", help: "For an API that does not give its schema, or one schema for several connections." },
        ]}
      />
      {from === "catalog" && <CatalogField label="Catalog" required />}
      <RadioField
        label="When a query does not fit the schema" value={textOf(config, "schema_validation") === "warn" ? "warn" : "strict"} onChange={(v) => set({ schema_validation: v === "warn" ? v : undefined })}
        options={[
          { value: "strict", label: "Refuse it", help: "It is not sent, and the answer says what does not fit." },
          { value: "warn", label: "Send it, and say what does not fit", help: "For an API that has changed since its schema was read." },
        ]}
      />
    </Group>
  );
}

/** An API that is asked with queries (#3476). */
export function GraphqlFields() {
  return (
    <>
      <Group>
        <TextOf k="endpoint_url" label="Address" required max={300} help="The address that queries are sent to." check={wrongAddress} />
        <SignInAgain />
        <AuthFields />
      </Group>
      <HeaderFields />
      <SchemaFields />
      <Group title="What is allowed">
        <YesOf k="read_only" label="Only reading" help="Queries that change something (mutations) are refused, for everybody." />
        <FormFold label="Limits">
          <NumberOf k="max_query_depth" label="Most levels in a query" min={1} max={1000} help="If empty, 15. A query that goes deeper is refused." />
          <NumberOf k="namespace_depth" label="Most parts in the name of an operation" min={1} max={10} help="If empty, 3. It matters only when a schema sorts its operations into groups, such as store.order.create." />
          <Connect /><Call /><Answer /><AtOnce />
        </FormFold>
      </Group>
    </>
  );
}

const MOST_HOSTS = 10;

function OtherHosts() {
  const { config, set } = useEditor();
  const [rows, setRows] = useState<Row[]>(() => (Array.isArray(config.additional_hosts) ? config.additional_hosts : []).map((host, i) => ({ id: `host-${i}`, cells: { host: String(host) } })));
  const address = textOf(config, "base_url");
  const columns: RowColumn[] = [{ id: "host", label: "Host", placeholder: "uploads.example.com", code: true, required: true, check: (v) => wrongOtherHost(v, address) }];
  const change = (next: Row[]) => {
    setRows(next);
    const hosts = filled(columns, next).map((r) => cellOf(r, "host").toLowerCase());
    set({ additional_hosts: hosts.length ? hosts : undefined });
  };
  return (
    <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-1">
      <span className="font-semibold">Other hosts of the same company</span>
      <p className="text-xs text-muted-foreground">Only if some operations are at another host. The key or sign-in below is sent there too. Up to {MOST_HOSTS}.</p>
      <Rows label="Other hosts of the same company" one="host" columns={columns} rows={rows} onChange={change} max={MOST_HOSTS} />
    </div>
  );
}

const OLD = "openapi_spec";

/** An API description that an old version kept in the settings. Nothing reads it any more. */
function OldDescription() {
  const { connection, config, set } = useEditor();
  const make = useDescriptionToCatalog(connection?.name ?? "");
  if (!(OLD in config)) return null;
  const catalog = textOf(config, "catalog_id");
  const text = config[OLD];
  const turn = () => make.mutate(undefined, { onSuccess: ({ id }) => { set({ catalog_id: id, [OLD]: undefined }); toast({ text: "A catalog is made from it, and chosen here." }); } });
  return (
    <Note tone="warn" title="This connection has an old description of the API in its settings.">
      It is not read any more. {catalog ? "The catalog below is used." : "Assistants cannot look up the operations until there is a catalog."}
      {make.error && <p role="alert" className="text-destructive">No catalog was made: {make.error.message}</p>}
      <div className="mt-1.5 flex flex-wrap gap-2">
        {!catalog && connection && <Button type="button" variant="outline" busy={make.isPending && "Making a catalog…"} onClick={turn}>Turn it into a catalog</Button>}
        <Button type="button" variant="outline" onClick={() => { set({ [OLD]: undefined }); toast({ text: "The old description is removed. It is gone after you save.", undo: () => set({ [OLD]: text }) }); }}>Remove it</Button>
      </div>
    </Note>
  );
}

function Description() {
  const { config, set } = useEditor();
  return (
    <Group title="What the API can do">
      <OldDescription />
      <CatalogField label="API catalog" help="It describes the operations. Without one, assistants cannot look them up: someone has to tell them the method and the path." />
      {textOf(config, "catalog_id") && (
        <CheckField
          label="Add the pages and automations of this company" value={config.trust_level === "trusted"} onChange={(on) => set({ trust_level: on ? "trusted" : undefined })}
          help="Some catalogs name knowledge pages and automations of the company behind the API. They are added for people who can use this connection."
        />
      )}
    </Group>
  );
}

function Recorded() {
  const { start, config } = useEditor();
  const [kept, was] = [config.keep_call_arguments !== false, start.keep_call_arguments !== false];
  return (
    <Group title="What is recorded">
      <YesOf k="keep_call_arguments" usual label="Keep what is sent" help="The records of calls keep the path, query, headers and text that were sent. Turn it off when personal data is sent here." />
      {!kept && was && <Note tone="warn">After you save, nobody can look up what was sent in new calls. Older records stay as they are. An automation that prints, saves or returns a value still stores it.</Note>}
      {!kept && !was && <p className="text-xs text-muted-foreground">Records keep who called, when, the operation, the result and the sizes.</p>}
    </Group>
  );
}

/** A web API (#3477). */
export function ApiFields() {
  return (
    <>
      <Group>
        <TextOf k="base_url" label="Address" required max={300} help="The part that every operation starts with." check={wrongAddress} />
        <OtherHosts />
        <SignInAgain />
        <AuthFields />
      </Group>
      <HeaderFields />
      <Description />
      <Recorded />
      <Group>
        <FormFold label="Limits">
          <SizeOf k="max_file_mb" per={MB} label="Largest file that is sent" units={["MB", "GB"]} min={MB} max={2048 * MB} example="100 MB" help="Whole MB. If empty, 100 MB. At most 2,048 MB." also={(n) => (n % MB ? "Enter whole MB, such as 2." : "")} />
          <Connect /><Call /><Answer /><AtOnce />
        </FormFold>
      </Group>
    </>
  );
}
