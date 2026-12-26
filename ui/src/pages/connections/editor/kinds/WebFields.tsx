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

const Connect = () => <LengthOf k="connect_timeout" label="Connection timeout" units={["s", "m"]} min={1} max={HOUR} example="10 seconds" help="Default: 10 seconds." />;
const Call = ({ label = "Call timeout" }: { label?: string }) => <LengthOf k="call_timeout" label={label} units={["s", "m"]} min={1} max={HOUR} example="60 seconds" help="Default: 60 seconds." />;
const Answer = () => <SizeOf k="max_response_bytes" label="Maximum response size" units={["KB", "MB", "GB"]} min={KB} max={2 * KB ** 3} example="10 MB" help="Default: 10 MB. Larger responses are rejected." />;
const AtOnce = () => <NumberOf k="max_concurrent_calls" label="Maximum concurrent calls" min={1} max={32} help="1 to 32, for all servers of the portal together. Leave empty for no limit. Additional calls wait, and the waiting time counts toward the call timeout." />;

/** The sign-in belongs to the address. After a change, somebody has to sign in again. */
function SignInAgain() {
  const { connection, way, moved } = useEditor();
  const signedIn = connection?.sign_in && connection.sign_in.state !== "never";
  if (way !== "person" || !moved || !signedIn) return null;
  return <Note tone="warn" title="Someone must sign in again after you save.">The current sign-in is for the old URL.</Note>;
}

/** The tools of another server (#3475). */
export function McpFields() {
  return (
    <Group>
      <TextOf k="endpoint" label="URL" required max={300} missing="Enter the URL of the server, such as https://tools.example.com/mcp." help="Also called server URL or MCP endpoint." check={wrongAddress} />
      <SignInAgain />
      <AuthFields />
      <FormFold label="Timeouts"><Connect /><Call label="Call timeout" /></FormFold>
    </Group>
  );
}

function SchemaFields() {
  const { config, set } = useEditor();
  const [from, setFrom] = useState(textOf(config, "catalog_id") ? "catalog" : "api");
  return (
    <Group title="Schema">
      <RadioField
        label="Source" value={from} onChange={(v) => { setFrom(v); if (v === "api") set({ catalog_id: undefined }); }}
        options={[
          { value: "api", label: "API", help: "The portal loads the schema from the API (introspection)." },
          { value: "catalog", label: "API catalog", help: "For APIs that do not publish their schema, or to share one schema between connections." },
        ]}
      />
      {from === "catalog" && <CatalogField label="Catalog" required />}
      <RadioField
        label="Schema validation" value={textOf(config, "schema_validation") === "warn" ? "warn" : "strict"} onChange={(v) => set({ schema_validation: v === "warn" ? v : undefined })}
        options={[
          { value: "strict", label: "Reject the query", help: "The query is not sent. The error message explains the difference." },
          { value: "warn", label: "Send the query with a warning", help: "Use this if the API may have changed since the schema was loaded." },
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
        <TextOf k="endpoint_url" label="URL" required max={300} help="The URL that queries are sent to." check={wrongAddress} />
        <SignInAgain />
        <AuthFields />
      </Group>
      <HeaderFields />
      <SchemaFields />
      <Group title="Permissions">
        <YesOf k="read_only" label="Read-only" help="Queries that change data (mutations) are rejected for everyone." />
        <FormFold label="Limits">
          <NumberOf k="max_query_depth" label="Maximum query depth" min={1} max={1000} help="Default: 15. Deeper queries are rejected." />
          <NumberOf k="namespace_depth" label="Maximum namespace depth" min={1} max={10} help="Default: 3. Applies to schemas that group their operations, such as store.order.create." />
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
      <span className="font-semibold">Additional hosts</span>
      <p className="text-xs text-muted-foreground">Required only if some operations use another host of the same provider. The credentials below are also sent there. Up to {MOST_HOSTS}.</p>
      <Rows label="Additional hosts" one="host" columns={columns} rows={rows} onChange={change} max={MOST_HOSTS} />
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
  const turn = () => make.mutate(undefined, { onSuccess: ({ id }) => { set({ catalog_id: id, [OLD]: undefined }); toast({ text: "A catalog was created from the description and selected here." }); } });
  return (
    <Note tone="warn" title="This connection contains an old API description.">
      It is no longer used. {catalog ? "The catalog below is used instead." : "Assistants cannot find the operations until a catalog is selected."}
      {make.error && <p role="alert" className="text-destructive">The catalog could not be created: {make.error.message}</p>}
      <div className="mt-1.5 flex flex-wrap gap-2">
        {!catalog && connection && <Button type="button" variant="outline" busy={make.isPending && "Creating catalog…"} onClick={turn}>Convert to catalog</Button>}
        <Button type="button" variant="outline" onClick={() => { set({ [OLD]: undefined }); toast({ text: "The old description was removed. It is deleted when you save.", undo: () => set({ [OLD]: text }) }); }}>Remove</Button>
      </div>
    </Note>
  );
}

function Description() {
  const { config, set } = useEditor();
  return (
    <Group title="API description">
      <OldDescription />
      <CatalogField label="API catalog" help="Describes the operations of the API. Without a catalog, assistants cannot find the operations and need the method and path from you." />
      {textOf(config, "catalog_id") && (
        <CheckField
          label="Add knowledge pages and automations of the provider" value={config.trust_level === "trusted"} onChange={(on) => set({ trust_level: on ? "trusted" : undefined })}
          help="Some catalogs include knowledge pages and automations of the API provider. They become available to everyone who can use this connection."
        />
      )}
    </Group>
  );
}

function Recorded() {
  const { start, config } = useEditor();
  const [kept, was] = [config.keep_call_arguments !== false, start.keep_call_arguments !== false];
  return (
    <Group title="Logging">
      <YesOf k="keep_call_arguments" usual label="Log request data" help="The call log then contains the path, query, headers and body of each request. Turn this off if requests contain personal data." />
      {!kept && was && <Note tone="warn">The request data of new calls is no longer logged. Existing entries are not changed. Automations that print, save or return a value still store it.</Note>}
      {!kept && !was && <p className="text-xs text-muted-foreground">The log still contains the person, time, operation, result and sizes.</p>}
    </Group>
  );
}

/** A web API (#3477). */
export function ApiFields() {
  return (
    <>
      <Group>
        <TextOf k="base_url" label="URL" required max={300} help="The base URL of all operations." check={wrongAddress} />
        <OtherHosts />
        <SignInAgain />
        <AuthFields />
      </Group>
      <HeaderFields />
      <Description />
      <Recorded />
      <Group>
        <FormFold label="Limits">
          <SizeOf k="max_file_mb" per={MB} label="Maximum upload size" units={["MB", "GB"]} min={MB} max={2048 * MB} example="100 MB" help="Whole number in MB. Default: 100 MB. Maximum: 2,048 MB." also={(n) => (n % MB ? "Enter a whole number, such as 2." : "")} />
          <Connect /><Call /><Answer /><AtOnce />
        </FormFold>
      </Group>
    </>
  );
}
