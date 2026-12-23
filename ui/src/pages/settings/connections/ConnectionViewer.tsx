import { AttributesCard } from "@/components/attributes/AttributesCard";
import { useState } from "react";
import { Trash2, Database, EyeOff } from "lucide-react";
import { useDeleteConnectionInstance } from "@/api/admin/hooks";
import type { EffectiveConnection } from "@/api/admin/types";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { CollapsibleMarkdown } from "@/components/renderers/CollapsibleMarkdown";
import { SectionCard } from "@/components/patterns/SectionCard";
import { WaitingBadge } from "@/components/secrets/WaitingBadge";
import { isWaiting, WaitingFor } from "@/components/secrets/WaitingFor";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";
import { GatewayActionBar, GatewayRulesDrawer } from "../GatewayActions";
import { ConnectionTestButton, canTestConnection } from "./ConnectionTestButton";
import { ConnectionOAuthStatusCard } from "../ConnectionOAuthStatusCard";
import { CONFIG_LABELS, kindColor, kindLabel } from "./constants";
import { shadowedOAuthKeys, storedOAuthGrant } from "./oauthVocabulary";
import { GatewayHealthDetail, NoCatalogNotice } from "./HealthBadges";
import { lacksCatalog } from "./connectionFilter";
import { GraphQLSchemaCard } from "./GraphQLSchemaCard";
import { ConnectionUsedByCard, UpstreamWarningsCard } from "./ApiUsageCards";
import { AppDBCards } from "./AppDBCards";
import { CallArgumentsCard } from "./CallArgumentsCard";
import { ReadOperationsCard } from "./ReadOperationsCard";
import { ConnectionHandlersCard } from "./ConnectionHandlersCard";

// ConfigRows renders the raw config key/value pairs of a connection, using the
// per-kind human labels where one exists and falling back to the raw key.
//
// A key in `shadowed` holds a value nothing reads: its canonical sibling is set
// and wins. It is struck through and labelled rather than listed as an equal,
// because listing both sets as equals is what let a real client id sit beside a
// placeholder with nothing saying which one the connection was live on (#1682).
function ConfigRows({
  kind,
  entries,
  shadowed,
}: {
  kind: string;
  entries: [string, unknown][];
  shadowed: string[];
}) {
  const labelMap = CONFIG_LABELS[kind] ?? {};
  return (
    <div className="divide-y rounded-md border">
      {entries.map(([key, value]) => {
        const displayValue =
          typeof value === "object" && value !== null
            ? JSON.stringify(value)
            : String(value);
        const displayLabel = labelMap[key];
        const isShadowed = shadowed.includes(key);
        // A field saved empty, such as a client not registered yet (#3016).
        const notSet = value === "" || value === null;
        return (
          <div key={key} className="flex items-center gap-4 px-4 py-2">
            <span
              className="w-48 shrink-0 truncate text-xs text-muted-foreground"
              title={key}
            >
              {displayLabel ?? key}
              {displayLabel && (
                <span className="ml-1 font-mono text-[10px] opacity-50">{key}</span>
              )}
            </span>
            <span
              className={cn(
                "flex-1 truncate font-mono text-xs",
                isShadowed && "text-muted-foreground line-through",
                notSet && "font-sans italic text-muted-foreground",
              )}
            >
              {notSet ? "Not set" : displayValue}
            </span>
            {isShadowed && (
              <Badge
                variant="outline"
                className="shrink-0 gap-1 text-[10px]"
                title={`Not in use: the canonical key overrides ${key}. Open the editor and save to remove it.`}
              >
                <EyeOff className="size-3" />
                shadowed
              </Badge>
            )}
          </div>
        );
      })}
    </div>
  );
}

export function ConnectionViewer({
  connection,
  isReadOnly,
  onEdit,
  onDeleted,
  onNavigate,
}: {
  connection: EffectiveConnection;
  isReadOnly: boolean;
  onEdit: () => void;
  onDeleted: () => void;
  onNavigate: (path: string) => void;
}) {
  const deleteMutation = useDeleteConnectionInstance();
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [rulesOpen, setRulesOpen] = useState(false);

  // description renders as the markdown subtitle above. Filter it out of the
  // raw Configuration rows so it is not shown twice. What an automatic
  // registration recorded is in the OAuth status card's own words (#3249).
  const hiddenConfigKeys = new Set([
    "description",
    "oauth_registration_details",
    "oauth_registration_access_token",
  ]);
  const configEntries = Object.entries(connection.config ?? {}).filter(
    ([key]) => !hiddenConfigKeys.has(key),
  );
  const shadowedKeys = shadowedOAuthKeys(connection.config ?? {});
  // The configuration file owns a connection it declares: the API refuses both
  // to delete one (that would take it out of every live toolkit until the next
  // restart put it back) and to save a record for one (the record applied to
  // the running process but the file's config came back at the next restart).
  // Withhold both affordances rather than let the operator find out from a 409.
  //
  // This replaced a note keyed on source === "both", which read "a fallback
  // version also exists in the config file". That was true when only a file
  // connection could produce "both"; the connection backfill gives every
  // file-configured connection a stored row, so "both" is now what an
  // admin-created connection reports as well, and the note claimed a file entry
  // that does not exist for exactly the connections it still reached.
  const fileOwned = connection.file_declared === true;

  return (
    <div className="space-y-6 p-6">
      {/* Header */}
      <div className="flex items-start justify-between">
        <div>
          <div className="flex flex-wrap items-center gap-2">
            <h2 className="text-lg font-semibold">{connection.name}</h2>
            {/* Kind is a category, not a status, so it carries its own tint
                from the shared kind palette on an outline badge. */}
            <Badge variant="outline" className={kindColor(connection.kind)}>
              {kindLabel(connection.kind)}
            </Badge>
            {isWaiting(connection) && <WaitingBadge />}
          </div>
          {connection.description && (
            <div className="mt-1">
              <CollapsibleMarkdown
                content={connection.description}
                maxHeightPx={200}
                // The detail pane is unfilled, so the fade has to match the
                // page the master/detail shell is laid on.
                fadeFrom="from-background"
              />
            </div>
          )}
          {fileOwned && (
            <p className="mt-1 text-xs text-muted-foreground">
              This connection is declared in the platform configuration file.
              Edit the file to change it, or remove it from the file to delete
              it.
            </p>
          )}
        </div>
        {!isReadOnly && !fileOwned && (
          <div className="flex gap-2">
            <Button type="button" size="sm" onClick={onEdit}>
              Edit
            </Button>
            <Button
              type="button"
              variant="outline"
              size="icon-sm"
              onClick={() => setConfirmDelete(true)}
              aria-label={`Delete ${kindLabel(connection.kind)}/${connection.name}`}
              className="text-muted-foreground hover:border-destructive/30 hover:bg-destructive/10 hover:text-destructive"
            >
              <Trash2 />
            </Button>
          </div>
        )}
      </div>

      <WaitingFor secrets={connection.waiting_for} onNavigate={onNavigate} />

      {/* An api connection with no catalog works, and nothing can discover
          what it does (#2271). */}
      {lacksCatalog(connection) && (
        <NoCatalogNotice onLink={!isReadOnly && !fileOwned ? onEdit : undefined} />
      )}

      {/* Every other kind's connection test. The mcp kind keeps the richer
          GatewayActionBar below, whose test can also probe a config that has
          not been saved yet. */}
      {canTestConnection(connection.kind) && !isReadOnly && (
        // Keyed by the connection, so selecting another one starts with no
        // result rather than showing the previous connection's answer under
        // this connection's name.
        <ConnectionTestButton
          key={`${connection.kind}/${connection.name}`}
          kind={connection.kind}
          name={connection.name}
        />
      )}

      {/* Gateway-specific actions: test, refresh, rules */}
      {connection.kind === "mcp" && !isReadOnly && (
        <GatewayActionBar
          connectionName={connection.name}
          connectionConfig={connection.config ?? {}}
          onOpenRules={() => setRulesOpen(true)}
        />
      )}
      {rulesOpen && connection.kind === "mcp" && (
        <GatewayRulesDrawer
          connectionName={connection.name}
          onClose={() => setRulesOpen(false)}
        />
      )}

      {/* The schema a graphql connection was last read with, and the two ways
          to make it current. Placed above the raw configuration because it is
          the state an operator comes here to check. */}
      {connection.kind === "graphql" && (
        <GraphQLSchemaCard
          connectionName={connection.name}
          isReadOnly={isReadOnly || fileOwned}
          catalogID={
            typeof connection.config?.catalog_id === "string"
              ? connection.config.catalog_id
              : undefined
          }
        />
      )}

      {/* What uses an api connection's operations and what its upstream
          has said about them (#2485, #2486). */}
      {connection.kind === "api" && (
        <>
          {connection.call_arguments && <CallArgumentsCard state={connection.call_arguments} />}
          <ReadOperationsCard connectionName={connection.name} readOnly={isReadOnly} />
          <ConnectionUsedByCard connectionName={connection.name} />
          <UpstreamWarningsCard connectionName={connection.name} />
        </>
      )}

      {connection.kind === "appdb" && (
        <AppDBCards connection={connection} readOnly={isReadOnly} />
      )}

      {/* The policies, transforms and watches on the connection's calls
          (#2436, #2634, #2635), for an administrator. */}
      <ConnectionHandlersCard connectionName={connection.name} />

      {/* Runtime reachability for gateway upstreams. Same state the
          list_connections MCP tool reports, so the admin UI and the tool
          never disagree about whether an upstream is up. */}
      {connection.health && <GatewayHealthDetail health={connection.health} />}

      {/* OAuth status — shown for every connection kind that supports
          authorization_code. The card hides itself when the
          connection's grant is not authorization_code, so it's safe to
          render unconditionally. Consistent surface across mcp / api /
          future kinds. */}
      {!isReadOnly && (
        <ConnectionOAuthStatusCard
          kind={connection.kind}
          name={connection.name}
          authMode={String(connection.config?.auth_mode ?? "")}
          grant={storedOAuthGrant(connection.config)}
        />
      )}

      {/* Metadata */}
      <div className="grid grid-cols-1 gap-4 sm:grid-cols-3">
        <InfoCard label="Kind" value={kindLabel(connection.kind)} />
        <InfoCard
          label="Created By"
          value={connection.created_by || "unknown"}
        />
        <InfoCard
          label="Last Updated"
          value={
            connection.updated_at
              ? new Date(connection.updated_at).toLocaleString()
              : "N/A"
          }
        />
      </div>

      {/* Config */}
      {configEntries.length > 0 && (
        <SectionCard
          title={
            <span className="flex items-center gap-2">
              <Database className="size-4 text-muted-foreground" />
              Configuration
            </span>
          }
        >
          {shadowedKeys.length > 0 && (
            <p className="mb-3 text-xs text-muted-foreground">
              This connection carries both OAuth configuration vocabularies. The
              canonical <code>oauth_*</code> keys are the ones in use; the
              struck-through values below are ignored. Open the editor and save
              to drop them.
            </p>
          )}
          <ConfigRows
            kind={connection.kind}
            entries={configEntries}
            shadowed={shadowedKeys}
          />
        </SectionCard>
      )}

      <AttributesCard kind="connection" id={`${connection.kind}/${connection.name}`} onNavigate={onNavigate} />

      <ConfirmDialog
        open={confirmDelete}
        onOpenChange={setConfirmDelete}
        destructive
        title="Delete Connection"
        description={
          <>
            Are you sure you want to delete{" "}
            <code className="font-mono">
              {kindLabel(connection.kind)}/{connection.name}
            </code>
            ? This cannot be undone.
          </>
        }
        confirmLabel="Delete"
        loading={deleteMutation.isPending}
        onConfirm={() => {
          deleteMutation.mutate(
            { kind: connection.kind, name: connection.name },
            { onSuccess: onDeleted },
          );
          setConfirmDelete(false);
        }}
      />
    </div>
  );
}

function InfoCard({ label, value }: { label: string; value: string }) {
  return (
    <div className="rounded-md border bg-muted/20 px-3 py-2">
      <p className="text-xs font-medium text-muted-foreground">{label}</p>
      <p className="truncate text-sm font-medium">{value}</p>
    </div>
  );
}
