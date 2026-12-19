import { useState } from "react";
import { HelpDialog } from "@/components/HelpDialog";
import {
  ApiGatewayAuthHelp,
  ApiGatewayTLSHelp,
} from "../ApiGatewayHelpContent";
import { ApiGatewayAuthFields } from "./ApiGatewayAuthFields";
import {
  ConfigField,
  ConfigGroup,
  ConfigSelect,
  asStringMap,
  update,
  type ConfigFormProps,
} from "./fields";
import { SensitiveKeyValueEditor } from "./keyvalue";
import { TLSMaterialEditor } from "./TlsMaterialEditor";
import { APICatalogPicker, LegacyOpenAPISpecBanner } from "./ApiCatalogPicker";
import { AdditionalHosts } from "./AdditionalHosts";
import { KeepCallArgumentsField } from "./CallArgumentsCard";

const TRUST_LEVELS = [
  { value: "untrusted", label: "Untrusted (default)" },
  { value: "trusted", label: "Trusted" },
];

// ApiGatewayConfigForm renders the editor for kind=api connections —
// the HTTP API gateway. Field shape matches the apigateway toolkit
// config (see pkg/toolkits/apigateway/config.go): base_url, the auth
// block (ApiGatewayAuthFields), TLS material, static headers, the
// catalog reference, timeouts and max_response_bytes.
export function ApiGatewayConfigForm({
  config,
  onChange,
  connectionName,
  isCreate,
  savedKeepsArguments = true,
}: ConfigFormProps & {
  connectionName: string;
  isCreate: boolean;
  /** Whether the saved connection keeps its call arguments (#3183); a new one does. */
  savedKeepsArguments?: boolean;
}) {
  const [authHelpOpen, setAuthHelpOpen] = useState(false);
  const [tlsHelpOpen, setTlsHelpOpen] = useState(false);

  return (
    <>
      <ConfigField
        label="Base URL"
        help="HTTPS URL of the upstream API (no trailing slash)."
        value={String(config.base_url ?? "")}
        onChange={(v) => onChange(update(config, "base_url", v))}
        placeholder="https://api.vendor.example.com"
        mono
        required
      />

      <AdditionalHosts config={config} onChange={onChange} />

      <ApiGatewayAuthFields
        config={config}
        onChange={onChange}
        kind="api"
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
          mode contributes. Required by APIs that demand both an OAuth bearer
          AND a separate key, e.g. Google&apos;s
          <code className="mx-1">x-goog-user-project</code> for quota billing or
          a vendor subscription header. Values are encrypted at rest; existing
          values are masked.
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
          keyPlaceholder="X-Goog-User-Project"
          valuePlaceholder="header value"
        />
      </ConfigGroup>

      <APICatalogPicker config={config} onChange={onChange} />
      <LegacyOpenAPISpecBanner config={config} onChange={onChange} />

      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <ConfigField
          label="Connect timeout"
          help="Initial dial timeout (e.g. 10s, 1m)."
          value={String(config.connect_timeout ?? "")}
          onChange={(v) => onChange(update(config, "connect_timeout", v))}
          placeholder="10s"
          mono
        />
        <ConfigField
          label="Call timeout"
          help="Per-call upstream timeout (e.g. 60s)."
          value={String(config.call_timeout ?? "")}
          onChange={(v) => onChange(update(config, "call_timeout", v))}
          placeholder="60s"
          mono
        />
      </div>

      <ConfigField
        label="Max response bytes"
        help="Upstream read cap: the most the gateway reads of any one response (a page of a walk, an inline call). The only size limit a REST gateway client or a script meets: a response past it fails with 413 rather than arriving cut. What reaches a model is set once for the platform (tools.result_budget), not per connection. Default 10485760 (10 MiB)."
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

      <ConfigSelect
        label="Trust level"
        value={String(config.trust_level ?? "untrusted")}
        onChange={(v) => onChange(update(config, "trust_level", v))}
        options={TRUST_LEVELS}
        help="Trusted lets this connection's API catalog import its vendor's knowledge pages and automations, for people whose persona reaches this connection. Untrusted imports nothing."
      />

      <KeepCallArgumentsField config={config} onChange={onChange} savedKeeps={savedKeepsArguments} />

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
