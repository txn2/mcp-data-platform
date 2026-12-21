import { KeySquare } from "lucide-react";
import { useEffectiveConnections } from "@/api/admin/hooks";
import { SectionCard } from "@/components/patterns/SectionCard";
import { WaitingBadge } from "@/components/secrets/WaitingBadge";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { ConfigField } from "@/pages/settings/connections/fields";
import { mayUse, scopeRows, type ScopeRow } from "./connectionScope";
import { SEED_EXAMPLE, type SecretForm } from "./secretForm";

const SHOWN_ONCE = "Never shown again after it is saved.";

// WORDS are the panel's own for a value and for an authenticator seed.
const WORDS: Record<SecretForm["kind"], { title: string; label: string; help: string; save: string; example?: string }> = {
  value: { title: "Enter the value", label: "Value", help: SHOWN_ONCE, save: "Save value" },
  totp: {
    title: "Enter the seed",
    label: "Seed",
    help: `The otpauth://totp/... URI the provider's QR code holds, or the bare base32 seed. ${SHOWN_ONCE}`,
    save: "Save seed",
    example: SEED_EXAMPLE,
  },
};

// EnterValue gives a waiting secret its value or seed (#3199). Whoever does it
// may not be who created the secret, so the connections that may use the value
// are listed first, with where each sends it, and saving sends the list as it
// is shown here.
export function EnterValue({
  name,
  form,
  saving,
  onChange,
  onSave,
  onNavigate,
}: {
  name: string;
  form: SecretForm;
  saving: boolean;
  onChange: (value: string) => void;
  onSave: () => void;
  onNavigate: (path: string) => void;
}) {
  const { data, isLoading, isError } = useEffectiveConnections();
  const rows = scopeRows(name, form.connections, data ?? []);
  const seed = form.kind === "totp";
  const words = WORDS[form.kind];
  return (
    <SectionCard
      title={
        <span className="flex items-center gap-2">
          <KeySquare className="size-4 text-muted-foreground" />
          {words.title}
        </span>
      }
      action={<WaitingBadge />}
    >
      <div className="space-y-3">
        {rows.length > 0 && <p className="text-sm text-muted-foreground">{mayUse(rows, seed)}</p>}
        {isError && (
          <Alert variant="destructive" className="py-2">
            <AlertDescription>The connections could not be read, so their addresses are not shown.</AlertDescription>
          </Alert>
        )}
        <ScopeTable rows={rows} known={!isLoading && !isError} onNavigate={onNavigate} />
        <ConfigField
          label={words.label}
          sensitive
          mono={seed}
          value={form.value}
          onChange={onChange}
          placeholder={words.example}
          help={words.help}
        />
        <Button type="button" onClick={onSave} disabled={saving || isLoading}>
          {words.save}
        </Button>
      </div>
    </SectionCard>
  );
}

/** ScopeTable is each connection that may use the secret, where it sends it and whether it is waiting for it. */
function ScopeTable({ rows, known, onNavigate }: { rows: ScopeRow[]; known: boolean; onNavigate: (path: string) => void }) {
  if (rows.length === 0) return null;
  return (
    <div className="rounded-md border">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Connection</TableHead>
            <TableHead>Address</TableHead>
            <TableHead>State</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.map((row) => (
            <TableRow key={`${row.connection?.kind ?? ""}/${row.name}`}>
              <TableCell className="whitespace-normal break-words">
                <ConnectionName row={row} onNavigate={onNavigate} />
              </TableCell>
              <TableCell className="whitespace-normal break-all font-mono text-xs">
                {row.use ? (
                  <span className="font-sans text-muted-foreground">{row.use}</span>
                ) : (
                  row.addresses.map((a) => <div key={a}>{a}</div>)
                )}
              </TableCell>
              <TableCell className="text-sm text-muted-foreground">
                <ScopeState row={row} known={known} />
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  );
}

function ConnectionName({ row, onNavigate }: { row: ScopeRow; onNavigate: (path: string) => void }) {
  const { connection: c } = row;
  if (!c) return <span className="font-mono">{row.name}</span>;
  return (
    <button
      type="button"
      onClick={() => onNavigate(`/admin/connections?${new URLSearchParams({ kind: c.kind, name: c.name }).toString()}`)}
      className="break-all text-left text-primary hover:underline"
    >
      {c.name}
    </button>
  );
}

function ScopeState({ row, known }: { row: ScopeRow; known: boolean }) {
  if (row.waits) return <Badge variant="warning">Waiting for this secret</Badge>;
  if (row.use) return <>Platform use</>;
  if (!known) return null;
  return <>{row.connection ? "Allowed, does not use it" : "No connection has this name yet"}</>;
}
