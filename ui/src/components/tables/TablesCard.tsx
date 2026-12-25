import { useState } from "react";
import { Copy, Pin, Plus, RefreshCw, Trash2 } from "lucide-react";

import { useTableRegistrations } from "@/api/tables/hooks";
import { useKeepTable, useTablePlaces } from "@/api/tables/make";
import { isRegistrableType, type TableRegistration, type TableSourceKind } from "@/api/tables/types";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { FactCard } from "@/components/reading/FactCard";
import { ActionMenu, type Action } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { LoadingRows, NotLoaded } from "@/components/ui/say";
import { copyText } from "@/lib/copyLink";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { MakeTableSheet } from "./MakeTableSheet";

interface Props {
  kind: TableSourceKind;
  id: string;
  name: string;
  contentType: string;
  /** What the file is stored as, where its name says the kind. */
  fileName?: string;
  noun: string;
  version: number;
  /** Who may not make a table is told who can. */
  can: boolean;
  who: string;
}

/** The tables made from a file, for whoever keeps them. Nothing for a file that cannot be one. */
export function TablesCard(props: Props) {
  const { kind, id, contentType, fileName, can, noun, who } = props;
  if (!isRegistrableType(contentType, fileName)) return null;
  if (can) return <Kept {...props} key={`${kind} ${id}`} />;
  return <FactCard title="As a table"><p className="text-muted-foreground">Create a table so people and assistants can query this {noun} with SQL. {who} can create a table.</p></FactCard>;
}

/** How a table stands to its file, in one sentence. */
export function standing(t: TableRegistration, version: number): string {
  if (t.state === "converting") return t.columns.length ? `Updating to version ${version}. The version before can be queried until then` : "Being made. You can go on with something else";
  if (t.state === "failed" || t.follow_error) return `It could not be updated to version ${version}`;
  if (t.follow) return t.stale ? `Shows an earlier version. Updates to version ${version} in a few minutes` : "Uses the newest version";
  return t.stale ? "It stays at an earlier version" : "It stays at this version";
}

function Kept({ kind, id, name, noun, version }: Props) {
  const read = useTableRegistrations(kind, id);
  const places = useTablePlaces();
  const [making, setMaking] = useState(false);
  const tables = read.data?.table_registrations;
  const able = places.data?.some((p) => !p.reason);
  if (!able && tables?.length === 0) return null;
  return (
    <FactCard title="As a table" count={tables?.length} action={able && <Button type="button" variant="link" className="px-1" onClick={() => setMaking(true)}><Plus aria-hidden />Make a table</Button>}>
      {read.isError ? <NotLoaded small what="The tables of this file" onRetry={() => void read.refetch()} /> : <TheTables tables={tables} kind={kind} id={id} noun={noun} version={version} />}
      {making && <MakeTableSheet kind={kind} id={id} name={name} noun={noun} onClose={() => setMaking(false)} />}
    </FactCard>
  );
}

function TheTables({ tables, noun, ...file }: Pick<Props, "kind" | "id" | "noun" | "version"> & { tables?: TableRegistration[] }) {
  if (!tables) return <LoadingRows rows={2} />;
  if (tables.length === 0) return <p className="text-muted-foreground">Create a table so people and assistants can query this {noun} with SQL.</p>;
  return <ul className="divide-y">{tables.map((t) => <li key={t.id}><OneTable table={t} {...file} /></li>)}</ul>;
}

const failedToast = (what: string) => (e: Error) => toast({ text: `${what}: ${e.message}` });

function OneTable({ table: t, kind, id, version }: { table: TableRegistration; kind: TableSourceKind; id: string; version: number }) {
  const { update, follow, drop } = useKeepTable(kind, id);
  const [asking, setAsking] = useState(false);
  const failed = t.state === "failed" || Boolean(t.follow_error);
  const again = () => update.mutate(t.id, { onSuccess: () => toast({ text: `“${t.table}” is updated to version ${version}` }), onError: failedToast("The table was not updated") });
  const turn = () => follow.mutate({ table: t.id, follows: !t.follow }, { onSuccess: () => toast({ text: t.follow ? `“${t.table}” stays at this version` : `“${t.table}” always has the newest version` }), onError: failedToast("The table was not changed") });
  const actions: Action[] = [
    { id: "copy", label: "Copy the name for a query", icon: Copy, onSelect: () => copyText(t.query_table, "The name of the table") },
    ...(t.stale ? [{ id: "update", label: `Update to version ${version}`, icon: RefreshCw, onSelect: again }] : []),
    { id: "follow", label: t.follow ? "Keep it at this version" : "Follow the newest version", icon: Pin, onSelect: turn },
  ];
  return (
    <div className="flex items-start gap-2 py-2">
      <div className="min-w-0 flex-1">
        <div className="font-mono text-code break-all">{t.table}</div>
        <p className="text-xs text-muted-foreground">In {t.connection}{t.columns.length > 0 && `, ${plural(t.columns.length, "column")}`}. {standing(t, version)}</p>
        {failed && <p className="text-xs text-muted-foreground wrap-anywhere">{t.conversion_error ?? t.follow_error}</p>}
        {failed && <Button type="button" variant="link" className="px-0" busy={update.isPending && "Updating…"} onClick={again}>Update to version {version}</Button>}
      </div>
      <ActionMenu label={`More for ${t.table}`} groups={[actions]} destructive={[{ id: "drop", label: "Delete table…", icon: Trash2, onSelect: () => setAsking(true) }]} />
      <ConfirmDialog
        open={asking}
        onOpenChange={setAsking}
        destructive
        title={`Delete the table “${t.table}”?`}
        description="Questions and reports that read this table stop working. The data it was made from is not deleted."
        confirmLabel="Delete table"
        cancelLabel="Keep it"
        busyLabel="Deleting…"
        loading={drop.isPending}
        error={drop.error?.message}
        onConfirm={() => drop.mutate(t.id, { onSuccess: () => { setAsking(false); toast({ text: `“${t.table}” is deleted` }); } })}
      />
    </div>
  );
}
