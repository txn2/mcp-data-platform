import { useState } from "react";
import { KeySquare, Trash2 } from "lucide-react";
import {
  useConnections,
  useDeleteSecret,
  usePersonas,
  usePutSecret,
  useSecret,
  useSecretCode,
} from "@/api/admin/hooks";
import type { Secret } from "@/api/admin/types";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { LoadingIndicator } from "@/components/LoadingIndicator";
import { ItemProjectsLine } from "@/components/projects/ItemProjectsLine";
import { PageHeader } from "@/components/patterns/PageHeader";
import { relativeTime } from "@/components/provenance/parts";
import { WaitingBadge } from "@/components/secrets/WaitingBadge";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { ConfigField, ConfigGroup } from "@/pages/settings/connections/fields";
import { ConnectionPicker } from "./ConnectionPicker";
import { EnterValue } from "./EnterValue";
import {
  choices,
  EMPTY_FORM,
  forbidsPersonas,
  fromSecret,
  isPlatformUse,
  missingValue,
  placeholder,
  PLATFORM_USES,
  problems,
  type SecretForm,
  toggled,
  toInput,
} from "./secretForm";
import { ValueFields } from "./ValueFields";
import { sortNames } from "@/lib/sortByName";

// SecretEditor creates a secret, or changes one (#2051). The value is
// write-only: an edit shows an empty field, and leaving it empty keeps the
// stored value. A secret is a value, or an authenticator seed whose current
// one-time code a request is sent (#2065). One created to have its value
// entered later (#3199) opens on the field it waits for.

export function SecretEditor({
  name,
  onBack,
  onSaved,
  onNavigate,
}: {
  /** name is the secret being edited, or undefined to create one. */
  name?: string;
  onBack: () => void;
  onSaved: (name: string) => void;
  onNavigate: (path: string) => void;
}) {
  const existing = useSecret(name ?? "");
  if (name && existing.isLoading) {
    return (
      <div className="flex justify-center py-16">
        <LoadingIndicator />
      </div>
    );
  }
  if (name && (existing.error || !existing.data)) {
    return (
      <div className="space-y-4">
        <PageHeader backLabel="Secrets" onBack={onBack} title={name} />
        <Alert variant="destructive" className="py-2">
          <AlertDescription>This secret could not be read.</AlertDescription>
        </Alert>
      </div>
    );
  }
  return (
    <EditorForm
      secret={name ? existing.data : undefined}
      onBack={onBack}
      onSaved={onSaved}
      onNavigate={onNavigate}
    />
  );
}

function EditorForm({
  secret,
  onBack,
  onSaved,
  onNavigate,
}: {
  secret?: Secret;
  onBack: () => void;
  onSaved: (name: string) => void;
  onNavigate: (path: string) => void;
}) {
  const creating = secret === undefined;
  const waiting = secret?.waiting === true;
  const [form, setForm] = useState<SecretForm>(
    secret ? fromSecret(secret) : EMPTY_FORM,
  );
  const [shown, setShown] = useState<string[]>([]);
  // A refusal is shown by the button that asked: the value's, or the form's.
  const [asked, setAsked] = useState<"value" | "form">("form");
  const put = usePutSecret();
  const set =
    <K extends keyof SecretForm>(key: K) =>
    (value: SecretForm[K]) =>
      setForm((f) => ({ ...f, [key]: value }));

  // A secret with no value yet has only its kind to change, so a kind needs a
  // new value only when there is one it replaces.
  const save = (from: "value" | "form") => {
    const required = from === "value" ? missingValue(form) : [];
    const found = [...required, ...problems(form, creating, waiting ? undefined : secret?.kind)];
    setAsked(from);
    setShown(found);
    if (found.length > 0) return;
    put.mutate(
      { name: form.name, body: toInput(form) },
      { onSuccess: (s) => onSaved(s.name) },
    );
  };

  const refusals = <Refusals shown={shown} error={put.error as Error | null} />;

  return (
    <div className="space-y-4">
      <EditorHeader secret={secret} onBack={onBack} />

      <SecretProjects secret={secret} onNavigate={onNavigate} />

      {secret && waiting && (
        <EnterValue
          name={secret.name}
          form={form}
          saving={put.isPending}
          onChange={set("value")}
          onSave={() => save("value")}
          onNavigate={onNavigate}
        />
      )}
      {asked === "value" && refusals}

      <ConfigGroup title="Secret">
        {creating && (
          <ConfigField
            label="Name"
            required
            mono
            value={form.name}
            onChange={set("name")}
            placeholder="portal_password"
            help={`A request references it as ${placeholder(form.name || "name", form.kind)}.`}
          />
        )}
        <ConfigField
          label="Description"
          value={form.description}
          onChange={set("description")}
        />
        <ValueFields form={form} creating={creating} waiting={waiting} set={set} />
      </ConfigGroup>

      <StoredSeed secret={secret} />

      <ConnectionsGroup
        chosen={form.connections}
        onChange={set("connections")}
      />
      <PlatformUsesGroup
        chosen={form.connections}
        onChange={(connections) =>
          setForm((f) => ({
            ...f,
            connections,
            personas: forbidsPersonas(connections) ? [] : f.personas,
          }))
        }
      />
      <PersonasGroup
        chosen={form.personas}
        onChange={set("personas")}
        disabled={forbidsPersonas(form.connections)}
      />

      {asked === "form" && refusals}
      <Actions
        creating={creating}
        saving={put.isPending}
        onCancel={onBack}
        onSave={() => save("form")}
      />
    </div>
  );
}

const PURPOSE =
  "A request names it as a placeholder; the platform fills in the value, or an authenticator seed's current code, as the request is sent.";

/** EditorHeader names the secret, marked and with who created it while it has no value. */
function EditorHeader({ secret, onBack }: { secret?: Secret; onBack: () => void }) {
  if (!secret) {
    return <PageHeader backLabel="Secrets" onBack={onBack} icon={KeySquare} title="New secret" subtitle={PURPOSE} />;
  }
  return (
    <PageHeader
      backLabel="Secrets"
      onBack={onBack}
      icon={KeySquare}
      title={
        <span className="flex flex-wrap items-center gap-2">
          {secret.name}
          {secret.waiting && <WaitingBadge />}
        </span>
      }
      urn={placeholder(secret.name, secret.kind)}
      subtitle={secret.waiting ? `Created by ${secret.created_by_agent ? "the agent of " : ""}${secret.created_by}, ${relativeTime(secret.created_at)}.` : PURPOSE}
      actions={<DeleteButton name={secret.name} onDeleted={onBack} />}
    />
  );
}

/** StoredSeed is what an authenticator seed's codes are computed with, once it has one. */
function StoredSeed({ secret }: { secret?: Secret }) {
  if (secret?.kind !== "totp" || !secret.totp) return null;
  return <SeedGroup name={secret.name} params={secret.totp} />;
}

/** SecretProjects is the projects a stored secret is linked to, and Add to project (#3158). */
function SecretProjects({
  secret,
  onNavigate,
}: {
  secret?: Secret;
  onNavigate: (path: string) => void;
}) {
  if (!secret) return null;
  return (
    <ItemProjectsLine
      kind="secret"
      id={secret.name}
      name={secret.name}
      onNavigate={onNavigate}
    />
  );
}

/** SeedGroup shows a stored seed's parameters, and its current code on request
 * so an administrator can compare it with the authenticator app. Reading the
 * code does not use it up: the next request may be sent the same one. */
function SeedGroup({ name, params }: { name: string; params: { algorithm: string; digits: number; period: number } }) {
  const [asked, setAsked] = useState(false);
  const current = useSecretCode(name, asked);
  return (
    <ConfigGroup title="Authenticator seed">
      <dl className="grid grid-cols-3 gap-3 text-sm">
        <div>
          <dt className="text-xs text-muted-foreground">Algorithm</dt>
          <dd className="font-mono">{params.algorithm}</dd>
        </div>
        <div>
          <dt className="text-xs text-muted-foreground">Digits</dt>
          <dd className="font-mono">{params.digits}</dd>
        </div>
        <div>
          <dt className="text-xs text-muted-foreground">Period</dt>
          <dd className="font-mono">{params.period} seconds</dd>
        </div>
      </dl>
      <div className="flex items-center gap-3">
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => (asked ? void current.refetch() : setAsked(true))}
          disabled={current.isFetching}
        >
          Current code
        </Button>
        {current.data && (
          <span className="text-sm" data-testid="current-code">
            <span className="font-mono text-base font-semibold tracking-widest">{current.data.code}</span>{" "}
            <span className="text-muted-foreground">{current.data.seconds_left} seconds left</span>
          </span>
        )}
        {current.error && (
          <span className="text-sm text-destructive">{(current.error as Error).message}</span>
        )}
      </div>
    </ConfigGroup>
  );
}

/** Refusals shows what the form found, then what the platform answered. */
function Refusals({ shown, error }: { shown: string[]; error: Error | null }) {
  return (
    <>
      {shown.length > 0 && (
        <Alert variant="destructive" className="py-2">
          <AlertDescription>
            <ul className="list-disc pl-4">
              {shown.map((p) => (
                <li key={p}>{p}</li>
              ))}
            </ul>
          </AlertDescription>
        </Alert>
      )}
      {error && (
        <Alert variant="destructive" className="py-2">
          <AlertDescription>{error.message}</AlertDescription>
        </Alert>
      )}
    </>
  );
}

function Actions({
  creating,
  saving,
  onCancel,
  onSave,
}: {
  creating: boolean;
  saving: boolean;
  onCancel: () => void;
  onSave: () => void;
}) {
  let label = creating ? "Create secret" : "Save changes";
  if (saving) label = "Saving...";
  return (
    <div className="flex justify-end gap-2">
      <Button
        type="button"
        variant="outline"
        onClick={onCancel}
        disabled={saving}
      >
        Cancel
      </Button>
      <Button type="button" onClick={onSave} disabled={saving}>
        {label}
      </Button>
    </div>
  );
}

// SECRET_KINDS are the connection kinds a stored secret can be used by: an
// api connection's requests fill it (#2051), an api, graphql or mcp
// connection's own configuration may name it (#2066), and so may a trino
// connection's password, an s3 connection's keys (#1806) and an application
// database's passwords (#2403).
const SECRET_KINDS = ["api", "graphql", "mcp", "trino", "s3", "appdb"];

function ConnectionsGroup({
  chosen,
  onChange,
}: {
  chosen: string[];
  onChange: (v: string[]) => void;
}) {
  const { data, isLoading } = useConnections();
  const known = (data?.connections ?? [])
    .filter((c) => SECRET_KINDS.includes(c.kind))
    .map((c) => c.name);
  const uses = chosen.filter(isPlatformUse);
  const connections = chosen.filter((n) => !isPlatformUse(n));
  return (
    <ConfigGroup title="Connections">
      <ConnectionPicker
        chosen={connections}
        known={known}
        loading={isLoading}
        onChange={(next) => onChange(sortNames([...next, ...uses]))}
      />
      <p className="text-xs text-muted-foreground">
        The connections whose requests may carry this value.
      </p>
    </ConfigGroup>
  );
}

/** PlatformUsesGroup offers the uses of a secret that are not connections,
 * which the platform reads itself (#2388). They are kept in allow_connections
 * under their reserved names, beside the connections. */
function PlatformUsesGroup({
  chosen,
  onChange,
}: {
  chosen: string[];
  onChange: (v: string[]) => void;
}) {
  return (
    <ConfigGroup title="Platform uses">
      <p className="text-xs text-muted-foreground">
        Uses the platform reads the secret for itself, never sending it through a connection. A
        secret bot checks use names no personas.
      </p>
      <fieldset aria-label="Platform uses" className="grid gap-1.5">
        {PLATFORM_USES.map((u) => (
          <label key={u.name} className="flex items-center gap-2 text-sm">
            <input
              type="checkbox"
              className="size-4 accent-primary"
              checked={chosen.includes(u.name)}
              onChange={() => onChange(toggled(chosen, u.name))}
            />
            <span className="font-mono">{u.name}</span>
            <span className="text-muted-foreground">{u.label}</span>
          </label>
        ))}
      </fieldset>
    </ConfigGroup>
  );
}

function PersonasGroup({
  chosen,
  onChange,
  disabled,
}: {
  chosen: string[];
  onChange: (v: string[]) => void;
  /** disabled is a secret bot checks use, which names no personas. */
  disabled: boolean;
}) {
  const { data, isLoading } = usePersonas();
  const known = (data?.personas ?? []).map((p) => p.name);
  return (
    <ConfigGroup title="Personas">
      <p className="text-xs text-muted-foreground">
        {disabled
          ? "A secret bot checks use names no personas: the platform reads it for every request a bot check answers."
          : "The personas that may use the secret. With none chosen, any persona that can reach one of its connections may. The administrator persona always may."}
      </p>
      <Checklist
        label="Personas"
        names={choices(known, chosen)}
        chosen={chosen}
        onChange={onChange}
        disabled={disabled}
        empty={isLoading ? "Loading..." : "No persona is defined."}
      />
    </ConfigGroup>
  );
}

function Checklist({
  label,
  names,
  chosen,
  onChange,
  empty,
  disabled = false,
}: {
  label: string;
  names: string[];
  chosen: string[];
  onChange: (v: string[]) => void;
  empty: string;
  disabled?: boolean;
}) {
  if (names.length === 0)
    return <p className="text-sm text-muted-foreground">{empty}</p>;
  return (
    <fieldset aria-label={label} disabled={disabled} className="grid gap-1.5 sm:grid-cols-2 disabled:opacity-50">
      {names.map((n) => (
        <label key={n} className="flex items-center gap-2 text-sm">
          <input
            type="checkbox"
            className="size-4 accent-primary"
            checked={chosen.includes(n)}
            onChange={() => onChange(toggled(chosen, n))}
          />
          <span className="font-mono">{n}</span>
        </label>
      ))}
    </fieldset>
  );
}

function DeleteButton({
  name,
  onDeleted,
}: {
  name: string;
  onDeleted: () => void;
}) {
  const [open, setOpen] = useState(false);
  const remove = useDeleteSecret();
  return (
    <>
      <Button
        type="button"
        variant="outline"
        size="sm"
        onClick={() => setOpen(true)}
      >
        <Trash2 />
        Delete
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title={`Delete ${name}?`}
        description={`A request that still names ${placeholder(name)} is refused and sends nothing.`}
        confirmLabel="Delete"
        destructive
        loading={remove.isPending}
        error={remove.error ? (remove.error as Error).message : undefined}
        onConfirm={async () => {
          await remove.mutateAsync(name);
          setOpen(false);
          onDeleted();
        }}
      />
    </>
  );
}
