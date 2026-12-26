import { sayBulk } from "@/api/changes";
import { useDeleteSecrets, type SecretRow, type SecretUse } from "@/api/admin/hooks/secrets";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { firstOf } from "@/lib/peopleWords";
import { nameInTitle } from "@/lib/question";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { sayNamed } from "./words";

const STOPS: Record<SecretUse["kind"], (names: string[]) => string> = {
  connection: (n) => `${n.length === 1 ? "The connection" : "The connections"} ${firstOf(n)}: every call is refused.`,
  automation: (n) => `${n.length === 1 ? "The automation" : "The automations"} ${firstOf(n)}: the request that needs it is refused.`,
  application: (n) => `${n.length === 1 ? "The application" : "The applications"} ${firstOf(n)}: requests that need it are refused.`,
  bot_check: () => "Bot checks of endpoints: visitors cannot be checked.",
};

/** What stops without one secret: by kind where its uses are known, or the first by name. */
function WhatStops({ s, uses }: { s: SecretRow; uses?: SecretUse[] }) {
  if (s.used_by.total === 0) return <p>Nothing that the portal knows of uses it.</p>;
  if (!uses) return <p>{sayNamed(s.used_by)} {s.used_by.total === 1 ? "uses" : "use"} it. What needs it is refused.</p>;
  const kinds = [...new Set(uses.map((u) => u.kind))];
  return (
    <>
      <p>{s.waiting ? "This does not work until a new one is saved:" : "This stops working:"}</p>
      <ul className="mt-1 list-disc pl-5">{kinds.map((kind) => <li key={kind}>{STOPS[kind](uses.filter((u) => u.kind === kind).map((u) => u.name))}</li>)}</ul>
    </>
  );
}

const canDelete = (s: SecretRow) => !s.application && s.state !== "not_stored";

function Several({ rows }: { rows: SecretRow[] }) {
  const used = rows.filter((s) => s.used_by.total > 0);
  if (used.length === 0) return <p>Nothing that the portal knows of uses them.</p>;
  return <p>{used.length === 1 ? "One of them is" : `${used.length} of them are`} used: {firstOf(used.map((s) => s.name))}. The connections, automations and applications that use them are refused.</p>;
}

export function DeleteSecrets({ rows: asked, uses, onClose, onDone }: { rows: SecretRow[]; /** Of the one secret, where the page knows them. */ uses?: SecretUse[]; onClose: () => void; onDone: (names: string[]) => void }) {
  const remove = useDeleteSecrets();
  const rows = asked.filter(canDelete);
  const left = asked.filter((s) => !canDelete(s));
  const one = rows.length === 1 ? rows[0]! : null;
  if (rows.length === 0) return <ConfirmDialog open onOpenChange={onClose} blocked title="These cannot be deleted here" description="They belong to an application, or were never saved." />;
  const run = async () => {
    const result = await remove.mutateAsync(rows.map((s) => s.name)).catch((e: Error) => { throw new Error(`Nothing was deleted: ${e.message}.`); });
    const needs = one && one.used_by.total > 0 ? `. ${one.used_by.names[0]} still needs one with this name` : "";
    toast({ text: one ? `The secret ${nameInTitle(one.name, "secret")} is deleted${needs}` : sayBulk(result, ["secret", "secrets"], "deleted") });
    onDone(result.applied);
  };
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title={one ? `Delete the secret ${nameInTitle(one.name, "secret")}?` : `Delete ${plural(rows.length, "secret")}?`}
      name={one?.name}
      description={
        <>
          {one ? <WhatStops s={one} uses={uses} /> : <Several rows={rows} />}
          <p className="mt-2">The value cannot be brought back.</p>
          {left.length > 0 && <p className="mt-2">{firstOf(left.map((s) => s.name))} {left.length === 1 ? "is" : "are"} left out: {left.length === 1 ? "it belongs" : "they belong"} to an application, or nothing is saved under the name.</p>}
        </>
      }
      confirmLabel="Delete"
      cancelLabel={one ? "Keep it" : "Keep them"}
      destructive
      onConfirm={run}
    />
  );
}
