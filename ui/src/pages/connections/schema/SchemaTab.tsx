import { useMemo, useState, type ReactNode } from "react";

import type { ListedConnection } from "@/api/admin/hooks/connectionList";
import { useNewSchema, useSchema, useSchemaUses, type SchemaDifference, type SchemaState } from "@/api/admin/hooks/connectionSchema";
import { ofAdminConnection, type OperationDetail } from "@/api/apis/operations";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { Loading, LoadingRows, NotLoaded } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { Callers } from "@/pages/apis/operations/Callers";
import { OperationsView } from "@/pages/apis/operations/OperationsView";
import { Part } from "@/pages/apis/operations/Part";
import { useOperationsAddress } from "@/pages/apis/operations/useOperationsAddress";
import { pageOf } from "../words";
import { Difference } from "./Difference";
import { SchemaCard } from "./SchemaCard";
import { SchemaUpload } from "./SchemaUpload";
import { holdsOne, sayChanges } from "./words";

interface Props {
  connection: ListedConnection;
  currentPath: string;
  go: (path: string, opts?: { replace?: boolean }) => void;
}

/** What the schema that was just read has that the one before had not. */
function WhatChanged({ d, at, onHide }: { d: SchemaDifference; at?: string; onHide: () => void }) {
  const changes = sayChanges(d);
  return (
    <SectionCard title="What changed" action={<Button type="button" variant="link" onClick={onHide}>Hide</Button>}>
      <div className="grid gap-3">
        <p>{changes ? <>{at && <><When at={at} />: </>}{changes}.</> : "The schema was read. Its operations are the same as before."}</p>
        <Difference d={d} todo="Check if they still work." />
      </div>
    </SectionCard>
  );
}

/** Which automations, endpoints and prompts call one operation. */
function UsedHere({ name, op, go }: { name: string; op: OperationDetail; go: Props["go"] }) {
  const { data, isPending, isError, refetch } = useSchemaUses(name);
  const callers = data?.operations?.find((o) => o.operation_id === op.id)?.used_by ?? [];
  return (
    <Part title="Used here by">
      {isPending && <Loading label="Loading what uses it"><LoadingRows rows={2} /></Loading>}
      {isError && <NotLoaded small what="What uses it" onRetry={() => void refetch()} />}
      {data && (callers.length ? <Callers callers={callers} onNavigate={go} /> : <p>Nothing. A call that an automation puts together while it runs is not found.</p>)}
    </Part>
  );
}

/** Reading it again, with what is said when it is done. */
function useReading(name: string) {
  const fresh = useNewSchema(name);
  const [shown, setShown] = useState<{ d: SchemaDifference; at?: string } | null>(null);
  const done = (state: SchemaState, said: string) => {
    const d = state.difference;
    setShown(d && !d.first ? { d, at: state.fetched_at } : null);
    toast({ text: said });
  };
  const read = () => fresh.mutate({}, {
    onSuccess: (state) => {
      if (state.error || state.error_kind) return toast({ text: "The schema was not read." });
      const changes = state.difference && !state.difference.first && (sayChanges(state.difference) || "nothing changed");
      done(state, changes ? `The schema is read: ${changes}.` : `The schema is read. Assistants can use ${plural(state.operation_count, "operation")}.`);
    },
    onError: (e) => toast({ text: `The schema was not read: ${e.message}` }),
  });
  return { fresh, read, done, shown, hide: () => setShown(null) };
}

/** What the portal knows of a GraphQL API, and how it is made current (#3465). */
export function SchemaTab({ connection, currentPath, go }: Props) {
  const { name } = connection;
  const asked = useSchema(name);
  const { fresh, read, done, shown, hide } = useReading(name);
  const [uploading, setUploading] = useState(false);
  const s = asked.data;
  if (!s) {
    return (
      <SectionCard title="Schema">
        {asked.isError ? <NotLoaded small what="What the portal knows about this API" still="Calls may still work." onRetry={() => void asked.refetch()} /> : <Loading label="Loading the schema"><LoadingRows rows={6} /></Loading>}
      </SectionCard>
    );
  }
  const card = <SchemaCard connection={connection} schema={s} reading={fresh.isPending && !uploading} onRead={read} onUpload={() => { fresh.reset(); setUploading(true); }} go={go} />;
  const about = <div className="grid gap-3">{card}{shown && <WhatChanged {...shown} onHide={hide} />}</div>;
  return (
    <>
      {holdsOne(s) && s.operation_count > 0 ? <Operations connection={connection} currentPath={currentPath} go={go} about={about} /> : about}
      {holdsOne(s) && s.operation_count === 0 && <p className="mt-3">The schema has no operations, so there is nothing that assistants can call.</p>}
      {uploading && <SchemaUpload name={name} fresh={fresh} onClose={() => setUploading(false)} onUsed={(state) => { setUploading(false); done(state, `The uploaded schema is in use. It has ${plural(state.operation_count, "operation")}.`); }} />}
    </>
  );
}

function Operations({ connection, currentPath, go, about }: Props & { about: ReactNode }) {
  const source = useMemo(() => ofAdminConnection(connection.kind, connection.name), [connection.kind, connection.name]);
  const id = new URLSearchParams(/\?([^#]*)/.exec(currentPath)?.[1]).get("op");
  const at = useOperationsAddress(currentPath, go, {
    op: id ? { id, spec: "" } : null,
    to: (one, next) => {
      next.delete("op");
      if (one) next.set("op", one.id);
      return `${pageOf(connection, "schema")}${next.size ? `?${next}` : ""}`;
    },
  });
  return (
    <OperationsView
      source={source} at={at} start={about} startAside example="orders" vendor onNavigate={go}
      gone="The API may have removed or renamed it."
      usedBy={(op) => <UsedHere key="used" name={connection.name} op={op} go={go} />}
    />
  );
}
