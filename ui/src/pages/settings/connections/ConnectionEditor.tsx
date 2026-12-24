import { useId } from "react";
import { Save, Check, AlertCircle, TriangleAlert } from "lucide-react";
import { useConnectionKindKeys } from "@/api/admin/hooks";
import type { EffectiveConnection } from "@/api/admin/types";
import { cn } from "@/lib/utils";
import { MarkdownEditor } from "@/components/MarkdownEditor";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { AVAILABLE_KINDS, kindLabel } from "./constants";
import { ConfigSelect } from "./fields";
import { useConnectionForm } from "./useConnectionForm";
import { MissingKeys } from "./fields";
import {
  missingKeys,
  nearestKey,
  schemaRoute,
  unknownKeys,
} from "./configKeys";
import { TrinoConfigForm } from "./TrinoConfigForm";
import { S3ConfigForm } from "./S3ConfigForm";
import { GatewayConfigForm } from "./GatewayConfigForm";
import { ApiGatewayConfigForm } from "./ApiGatewayConfigForm";
import { GraphQLConfigForm } from "./GraphQLConfigForm";
import { PostgresConfigForm } from "./PostgresConfigForm";
import { refusalTitle } from "./clientRegistration";

interface EditorProps {
  connection: EffectiveConnection | null; // null = create mode
  onSave: (savedKind: string, savedName: string) => void;
  onCancel: () => void;
  onDirtyChange: (dirty: boolean) => void;
}

// kindArticle is "an" before a kind read aloud with a vowel sound ("an mcp",
// "an s3", "an api"), "a" otherwise.
const kindArticle = (kind: string) =>
  /^(mcp|s3|api)$/.test(kind) ? "an" : "a";

const KIND_OPTIONS = AVAILABLE_KINDS.map((k) => ({
  value: k,
  label: kindLabel(k),
}));

export function ConnectionEditor({
  connection,
  onSave,
  onCancel,
  onDirtyChange,
}: EditorProps) {
  const {
    isCreate,
    kind,
    setKind,
    name,
    setName,
    nameValid,
    description,
    setDescription,
    configObj,
    updateConfig,
    isConfigValid,
    saveSuccess,
    saveError,
    saveRefusal,
    saveWarnings,
    handleSave,
    isPending,
  } = useConnectionForm({ connection, onSave, onDirtyChange });
  const { data: kindKeys } = useConnectionKindKeys(kind);
  const ignored = unknownKeys(configObj, kindKeys);
  const missing = saveError ? missingKeys(saveError) : [];
  const nameID = useId();
  const nameHelpID = `${nameID}-help`;

  return (
    <div className="flex h-full flex-col">
      {/* Header */}
      <div className="flex items-center justify-between border-b bg-muted/10 px-6 py-3">
        <h2 className="text-sm font-semibold">
          {connection
            ? `Edit: ${kindLabel(connection.kind)}/${connection.name}`
            : "New Connection"}
        </h2>
        <div className="flex items-center gap-2">
          <Button type="button" variant="outline" size="sm" onClick={onCancel}>
            Cancel
          </Button>
          <Button
            type="button"
            size="sm"
            onClick={handleSave}
            disabled={
              isPending ||
              !isConfigValid ||
              (isCreate && (!name.trim() || !nameValid))
            }
            // Save confirmation is a transient success state on the button
            // itself, so the confirmation lands where the click did.
            className={cn(
              saveSuccess && "bg-ok text-white hover:bg-ok",
            )}
          >
            {saveSuccess ? (
              <>
                <Check />
                Saved
              </>
            ) : isPending ? (
              "Saving..."
            ) : (
              <>
                <Save />
                {isCreate ? "Create" : "Save"}
              </>
            )}
          </Button>
        </div>
      </div>

      {saveError && (
        <Alert
          variant="destructive"
          className="rounded-none border-x-0 border-t-0"
        >
          <AlertCircle />
          {saveRefusal && <AlertTitle>{refusalTitle(saveRefusal)}</AlertTitle>}
          <AlertDescription>
            {missing.length > 0 ? (
              <span>
                Not saved. Missing:{" "}
                {missing.map((k, i) => (
                  <span key={k}>
                    {i > 0 && ", "}
                    <code className="font-mono">{k}</code>
                  </span>
                ))}
                . The keys {kindArticle(kind)} {kind} connection takes are
                listed by <code className="font-mono">{schemaRoute(kind)}</code>
                .
              </span>
            ) : (
              saveError
            )}
          </AlertDescription>
        </Alert>
      )}
      {saveWarnings.length > 0 && ignored.length > 0 && (
        <Alert variant="warning" className="rounded-none border-x-0 border-t-0">
          <TriangleAlert />
          <AlertDescription>
            {ignored.map((k) => {
              const meant = nearestKey(k, kindKeys);
              return (
                <span key={k} className="block">
                  Saved. <code className="font-mono">{k}</code> is not a key{" "}
                  {kind} connections read, so it was stored and ignored.
                  {meant && (
                    <>
                      {" "}
                      Did you mean <code className="font-mono">{meant}</code>?
                    </>
                  )}
                </span>
              );
            })}
          </AlertDescription>
        </Alert>
      )}

      {/* Form */}
      <div className="flex-1 space-y-6 overflow-auto p-6">
        {/* Kind & Name */}
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <ConfigSelect
            label="Kind"
            value={kind}
            onChange={setKind}
            options={KIND_OPTIONS}
            disabled={!isCreate}
            help="Connection type. Cannot be changed after creation."
          />
          <div className="space-y-1.5">
            <Label htmlFor={nameID} className="text-xs">
              Identifier
            </Label>
            <Input
              id={nameID}
              type="text"
              value={name}
              onChange={(e) => {
                if (!isCreate) return;
                const raw = e.target.value.toLowerCase();
                const cleaned = raw.replace(/[^a-z0-9_-]/g, "");
                setName(cleaned);
              }}
              disabled={!isCreate}
              placeholder="prod-trino"
              pattern="^[a-z][a-z0-9_-]*$"
              maxLength={64}
              autoComplete="off"
              autoCapitalize="off"
              autoCorrect="off"
              spellCheck={false}
              aria-describedby={nameHelpID}
              aria-invalid={
                isCreate && name.length > 0 && !nameValid ? true : undefined
              }
              className="font-mono"
            />
            <p id={nameHelpID} className="text-xs text-muted-foreground">
              Machine identifier used in API routes and persona patterns.
              Lowercase letters, digits, hyphens, underscores. Must start with a
              letter. Cannot be changed after creation.
            </p>
            {isCreate && name.length > 0 && !nameValid && (
              <p className="text-xs text-destructive">
                Identifier must start with a lowercase letter.
              </p>
            )}
          </div>
        </div>

        {/* Description. MarkdownEditor sizes itself to its parent, so it gets a
            plain block parent rather than a stretched grid cell. */}
        <div className="space-y-1.5">
          <Label className="text-xs">Description</Label>
          <MarkdownEditor
            label="Description"
            value={description}
            onChange={setDescription}
            minHeight="160px"
            placeholder="What this connection is for... (usage notes, datasets/schemas, gotchas, owner/contact)"
          />
        </div>

        {/* Kind-specific configuration form */}
        <SectionCard title="Configuration">
          <MissingKeys.Provider value={missing}>
            <div className="space-y-4">
              <KindConfigForm
                kind={kind}
                config={configObj}
                onChange={updateConfig}
                name={name}
                isCreate={isCreate}
                keepsArguments={connection?.call_arguments?.kept ?? true}
                endpointRefused={saveRefusal === "registration-not-offered"}
              />
              {ignored.length > 0 && (
                <div className="space-y-1.5" data-testid="ignored-keys">
                  <Label className="text-xs">
                    Keys this kind does not read
                  </Label>
                  {ignored.map((k) => {
                    const meant = nearestKey(k, kindKeys);
                    return (
                      <div
                        key={k}
                        className="flex flex-wrap items-center gap-2 text-sm"
                      >
                        <code className="font-mono">{k}</code>
                        <Badge variant="warning">Ignored</Badge>
                        <span className="text-xs text-muted-foreground">
                          Stored as sent. Remove it
                          {meant ? (
                            <>
                              , or move its value to{" "}
                              <code className="font-mono">{meant}</code>
                            </>
                          ) : null}
                          .
                        </span>
                      </div>
                    );
                  })}
                </div>
              )}
            </div>
          </MissingKeys.Provider>
        </SectionCard>
        <p className="text-xs text-muted-foreground">
          What each key does:{" "}
          <code className="font-mono">{schemaRoute(kind)}</code>, and the
          knowledge page Adding a connection.
        </p>
      </div>
    </div>
  );
}

// KindConfigForm is the configuration form of one connection kind.
function KindConfigForm({
  kind,
  config,
  onChange,
  name,
  isCreate,
  keepsArguments,
  endpointRefused,
}: {
  kind: string;
  config: Record<string, unknown>;
  onChange: (config: Record<string, unknown>) => void;
  name: string;
  isCreate: boolean;
  keepsArguments: boolean;
  endpointRefused: boolean;
}) {
  return (
    <>
      {kind === "trino" && (
        <TrinoConfigForm config={config} onChange={onChange} />
      )}
      {kind === "s3" && <S3ConfigForm config={config} onChange={onChange} />}
      {kind === "mcp" && (
        <GatewayConfigForm
          config={config}
          onChange={onChange}
          endpointRefused={endpointRefused}
        />
      )}
      {kind === "api" && (
        <ApiGatewayConfigForm
          config={config}
          onChange={onChange}
          connectionName={name}
          isCreate={isCreate}
          savedKeepsArguments={keepsArguments}
        />
      )}
      {kind === "appdb" && (
        <PostgresConfigForm config={config} onChange={onChange} />
      )}
      {kind === "graphql" && (
        <GraphQLConfigForm
          config={config}
          onChange={onChange}
          connectionName={name}
          isCreate={isCreate}
        />
      )}
    </>
  );
}
