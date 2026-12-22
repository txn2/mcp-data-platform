import { useState } from "react";
import { HelpDialog } from "@/components/HelpDialog";
import {
  ApiGatewayAuthHelp,
  ApiGatewayTLSHelp,
} from "../ApiGatewayHelpContent";
import { ApiGatewayAuthFields } from "./ApiGatewayAuthFields";
import { APICatalogPicker, catalogsHref } from "./ApiCatalogPicker";
import {
  ConfigField,
  ConfigGroup,
  ConfigSelect,
  ConfigToggle,
  asStringMap,
  update,
  type ConfigFormProps,
} from "./fields";
import { SensitiveKeyValueEditor } from "./keyvalue";
import { TLSMaterialEditor } from "./TlsMaterialEditor";

const SCHEMA_VALIDATION = [
  {
    value: "strict",
    label: "Strict (default) — refuse a document the schema does not admit",
  },
  { value: "warn", label: "Warn — send it anyway and report the violations" },
];

// GraphQLConfigForm renders the editor for kind=graphql connections.
// The credential, TLS, static-header and timeout fields are the same
// ones the HTTP API gateway uses, because both kinds read them through
// internal/upstreamauth; the fields below the divider are this kind's
// own (see pkg/toolkits/graphql/config.go).
export function GraphQLConfigForm({
  config,
  onChange,
  connectionName,
  isCreate,
}: ConfigFormProps & { connectionName: string; isCreate: boolean }) {
  const [authHelpOpen, setAuthHelpOpen] = useState(false);
  const [tlsHelpOpen, setTlsHelpOpen] = useState(false);

  return (
    <>
      <ConfigField
        configKey="endpoint_url"
        label="Endpoint URL"
        help="Full URL documents are POSTed to. Unlike an HTTP API's base URL this is the whole address: a GraphQL endpoint has exactly one."
        value={String(config.endpoint_url ?? "")}
        onChange={(v) => onChange(update(config, "endpoint_url", v))}
        placeholder="https://api.example.com/graphql"
        mono
        required
      />

      <ApiGatewayAuthFields
        config={config}
        onChange={onChange}
        kind="graphql"
        connectionName={connectionName}
        isCreate={isCreate}
        onOpenHelp={() => setAuthHelpOpen(true)}
      />

      <TLSMaterialEditor
        config={config}
        onChange={onChange}
        onOpenHelp={() => setTlsHelpOpen(true)}
      />

      <ConfigGroup title="Static headers">
        <p className="text-xs text-muted-foreground">
          Headers added to every outbound request, in addition to whatever Auth
          mode contributes. This is where an upstream&apos;s tenant or folder
          routing goes — a vendor subscription key, or an ERP&apos;s folder
          header. The model never sets or overrides these. Values are encrypted
          at rest; existing values are masked.
        </p>
        <SensitiveKeyValueEditor
          entries={asStringMap(config.static_headers)}
          onChange={(next) =>
            onChange(
              update(
                config,
                "static_headers",
                Object.keys(next).length === 0 ? undefined : next,
              ),
            )
          }
          keyPlaceholder="x-tenant-id"
          valuePlaceholder="header value"
        />
      </ConfigGroup>

      <ConfigGroup title="Schema and documents">
        <APICatalogPicker
          config={config}
          onChange={onChange}
          label="Schema catalog"
          emptyLabel="— Read the schema from this endpoint —"
          help={
            <>
              Take this connection&apos;s schema from a catalog instead of
              reading the endpoint. The catalog holds one spec whose format is
              GraphQL (SDL), refreshed from its source like any other spec, and
              every connection pointing at it serves the same schema. Use it
              when the endpoint disables introspection, or when several
              connections speak to one API. Catalogs are managed under{" "}
              <a className="underline" href={catalogsHref()}>
                API Catalogs
              </a>
              .
            </>
          }
        />

        <ConfigSelect
          label="Schema validation"
          value={String(config.schema_validation ?? "strict")}
          onChange={(v) => onChange(update(config, "schema_validation", v))}
          options={SCHEMA_VALIDATION}
          help="What happens when a document does not validate against the schema the platform read from this endpoint. Strict refuses it and names the connection and when its schema was read, so schema drift diagnoses itself. Warn sends it and reports the violations alongside the answer — for a deployment whose endpoint has moved ahead of the stored schema."
        />

        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <ConfigField
            configKey="max_query_depth"
            label="Max query depth"
            help="Deepest selection a document may have. A deeply nested document is how one small request makes an endpoint do unbounded work. Default 15, which is deeper than any document Discover renders."
            type="number"
            value={String(config.max_query_depth ?? "")}
            onChange={(v) =>
              onChange(
                update(config, "max_query_depth", v ? Number(v) : undefined),
              )
            }
            placeholder="15"
          />
          <ConfigField
            configKey="namespace_depth"
            label="Namespace depth"
            help="How many segments an operation id may have when the schema is walked into operations. A flat schema indexes its root fields whatever this is; a namespaced one (package, entity, verb) needs 3. Default 3."
            type="number"
            value={String(config.namespace_depth ?? "")}
            onChange={(v) =>
              onChange(
                update(config, "namespace_depth", v ? Number(v) : undefined),
              )
            }
            placeholder="3"
          />
        </div>

        <ConfigToggle
          label="Read only"
          help="Refuse every mutation document on this connection, for every persona. Set it here once when an endpoint is mounted for reporting, rather than writing the same deny rule into every persona."
          checked={Boolean(config.read_only)}
          onChange={(v) =>
            onChange(update(config, "read_only", v || undefined))
          }
        />
      </ConfigGroup>

      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <ConfigField
          configKey="connect_timeout"
          label="Connect timeout"
          help="Initial dial timeout (e.g. 10s, 1m)."
          value={String(config.connect_timeout ?? "")}
          onChange={(v) => onChange(update(config, "connect_timeout", v))}
          placeholder="10s"
          mono
        />
        <ConfigField
          configKey="call_timeout"
          label="Call timeout"
          help="Per-call upstream timeout (e.g. 60s)."
          value={String(config.call_timeout ?? "")}
          onChange={(v) => onChange(update(config, "call_timeout", v))}
          placeholder="60s"
          mono
        />
      </div>

      <ConfigField
        configKey="max_response_bytes"
        label="Max response bytes"
        help="Upstream read cap: the most the platform reads of any one response. A response past it is refused rather than returned cut. What reaches a model is set once for the platform (tools.result_budget), not per connection. Default 10485760 (10 MiB)."
        type="number"
        value={String(config.max_response_bytes ?? "")}
        onChange={(v) =>
          onChange(
            update(config, "max_response_bytes", v ? Number(v) : undefined),
          )
        }
        placeholder="10485760"
      />

      <ConfigField
        configKey="max_concurrent_calls"
        label="Max concurrent calls"
        help="How many calls the upstream takes at once, across every replica. A call over it waits for a slot, and the wait counts against its own timeout. Empty or 0 is unlimited."
        type="number"
        value={String(config.max_concurrent_calls ?? "")}
        onChange={(v) =>
          onChange(
            update(config, "max_concurrent_calls", v ? Number(v) : undefined),
          )
        }
        placeholder="unlimited"
      />

      <HelpDialog
        open={authHelpOpen}
        onOpenChange={setAuthHelpOpen}
        title="Authentication modes"
      >
        <ApiGatewayAuthHelp />
      </HelpDialog>

      <HelpDialog
        open={tlsHelpOpen}
        onOpenChange={setTlsHelpOpen}
        title="TLS and mTLS"
      >
        <ApiGatewayTLSHelp />
      </HelpDialog>
    </>
  );
}
