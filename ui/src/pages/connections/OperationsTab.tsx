import { useMemo, useState } from "react";
import { Plus } from "lucide-react";
import { useMutation } from "@tanstack/react-query";

import { useAddReadOperation, useAPIRouteConnections, useConnectionWarnings, useRemoveReadOperation, type APIUpstreamWarning } from "@/api/admin/hooks";
import { useConnectionsChanged, type ListedConnection } from "@/api/admin/hooks/connectionList";
import { useCalledPaths, type ReadMark } from "@/api/admin/hooks/connectionPage";
import { Person } from "@/components/patterns/Person";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { Status } from "@/components/ui/status";
import { When } from "@/components/ui/values";
import type { Tone } from "@/lib/status";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { AddReadOperation } from "./AddReadOperation";
import { InnerLink } from "./InnerLink";
import { Beside, Few, Loaded } from "./parts";

// The operations of an API connection: the ones that only read though their
// method writes, and what the vendor warned about (#3462, #2921).

const FEW = 8;
type Op = Pick<ReadMark, "method" | "path">;
const keyOf = (o: Op) => `${o.method.toUpperCase()} ${o.path}`;

/** Marks an operation as only reading, or takes the mark away, with a way back. */
function useMarks(connection: ListedConnection) {
  const add = useAddReadOperation(connection.name);
  const remove = useRemoveReadOperation(connection.name);
  const changed = useConnectionsChanged();
  return useMutation({
    mutationFn: ({ op, on }: { op: Op; on: boolean }) => (on ? add : remove).mutateAsync({ method: op.method, path: op.path }),
    onSettled: () => changed(),
  });
}

function Mark({ mark, name, canChange, onRemove }: { mark: ReadMark; name?: string; canChange: boolean; onRemove: () => void }) {
  return (
    <li className="flex items-center gap-3 border-b py-2 last:border-b-0">
      <span className="min-w-0 flex-1 wrap-anywhere">
        {name && <b className="block font-medium">{name}</b>}
        <code className="block font-mono text-code">{keyOf(mark)}</code>
        {mark.gone && <span className="block"><Status tone="warn" word="Not in the API description any more" /></span>}
        <span className="block text-xs text-muted-foreground">Added by <Person email={mark.added_by} />, <When at={mark.added_at} />{mark.calls > 0 && `. ${plural(mark.calls, "call")} in 30 days`}</span>
      </span>
      {canChange && <Button type="button" variant="outline" aria-label={`Remove ${name || keyOf(mark)}`} onClick={onRemove}>Remove</Button>}
    </li>
  );
}

const WARNINGS: Record<APIUpstreamWarning["kind"], [Tone, string]> = {
  removed: ["bad", "No longer answers"],
  sunset: ["warn", "Will be closed"],
  deprecation: ["warn", "Outdated"],
};

function Warnings({ connection }: { connection: ListedConnection }) {
  const asked = useConnectionWarnings(connection.name);
  return (
    <SectionCard title="Warnings of the vendor">
      <Loaded from={asked} what="The warnings">{({ warnings }) => (warnings.length === 0 ? <p>None. The portal notices them when it calls the API.</p> : <ul>{warnings.map((w) => <Warning key={`${w.kind} ${w.operation}`} warning={w} />)}</ul>)}</Loaded>
    </SectionCard>
  );
}

function Warning({ warning: w }: { warning: APIUpstreamWarning }) {
  const [tone, word] = WARNINGS[w.kind];
  return (
    <li className="border-b py-2 last:border-b-0">
      <Status tone={tone} word={word} />
      <code className="block font-mono text-code wrap-anywhere">{w.operation}</code>
      <span className="block wrap-anywhere text-muted-foreground">{w.detail && `${w.detail}. `}Seen {plural(w.seen_count, "time")}, first <When at={w.first_seen_at} />, last <When at={w.last_seen_at} />.</span>
    </li>
  );
}

/** What the API description knows of the operations: their names, for the ones that are marked. */
function useKnown(connection: string) {
  const routes = useAPIRouteConnections();
  const operations = useMemo(() => routes.data?.connections.find((c) => c.name === connection)?.operations ?? [], [routes.data, connection]);
  const nameOf = (op: Op) => {
    const known = operations.find((o) => keyOf(o) === keyOf(op));
    return known?.summary || known?.operation_id;
  };
  return { operations, nameOf, loading: routes.isLoading };
}

/** The operations of an API connection. */
export function OperationsTab({ connection, go }: { connection: ListedConnection; go: (path: string) => void }) {
  const paths = useCalledPaths(connection);
  const { operations, nameOf, loading } = useKnown(connection.name);
  const change = useMarks(connection);
  const [adding, setAdding] = useState(false);
  const back = (op: Op, on: boolean) => () => change.mutate({ op, on }, { onError: (e) => toast({ text: `It could not be put back: ${e.message}` }) });
  const remove = (mark: ReadMark) => change.mutate({ op: mark, on: false }, {
    onSuccess: () => toast({ text: "The operation is removed. Draft runs need permission to change data for it again.", undo: back(mark, true) }),
    onError: (e) => toast({ text: `It was not removed: ${e.message}` }),
  });
  const add = (op: Op) => change.mutate({ op, on: true }, {
    onSuccess: () => {
      setAdding(false);
      toast({ text: "The operation is added", undo: back(op, false) });
    },
  });
  const close = () => {
    change.reset();
    setAdding(false);
  };
  const canAdd = connection.can_change && paths.data && !loading;
  const side = (
    <>
      <Warnings connection={connection} />
      <SectionCard title="All operations">
        {operations.length > 0 ? <InnerLink to={`/apis?connection=${encodeURIComponent(connection.name)}`} go={go}>See them in APIs</InnerLink> : <p>They are not known without an API description.</p>}
      </SectionCard>
    </>
  );
  return (
    <>
      <Beside side={side}>
        <SectionCard title="Operations that only read" action={canAdd && <Button type="button" variant="outline" onClick={() => setAdding(true)}><Plus aria-hidden />Add an operation</Button>}>
          <div className="grid gap-2">
            <p>Draft runs of automations may call these without permission to change data. Without this list, only calls such as GET count as reading.</p>
            <Loaded from={paths} what="The operations">
              {({ marks }) => (marks.length === 0
                ? <p><b>None yet.</b> A draft run without permission to change data refuses every POST, PUT, PATCH and DELETE.</p>
                : <Few items={marks} few={FEW} label="Operations that only read" idOf={keyOf}>{(m) => <Mark mark={m} name={nameOf(m)} canChange={connection.can_change} onRemove={() => remove(m)} />}</Few>)}
            </Loaded>
          </div>
        </SectionCard>
      </Beside>
      {adding && paths.data && <AddReadOperation operations={operations} paths={paths.data} busy={change.isPending} error={change.error?.message} onClose={close} onAdd={add} />}
    </>
  );
}
