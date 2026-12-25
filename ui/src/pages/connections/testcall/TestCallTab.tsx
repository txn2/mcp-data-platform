import { useEffect, useRef, useState } from "react";
import { ArrowLeft } from "lucide-react";

import type { ListedConnection } from "@/api/admin/hooks/connectionList";
import { useConnectionHandlers, useTestCall } from "@/api/admin/hooks/connectionHandlers";
import { ofAdminConnection, useOperation } from "@/api/apis/operations";
import { useNames } from "@/api/portal/hooks/names";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { NotLoaded } from "@/components/ui/say";
import { inBase } from "@/lib/inApp";
import { pageOf } from "../words";
import { CallForm } from "./CallForm";
import { emptyDraft, testOf, type CallDraft } from "./draft";
import { TestResult, type Tested } from "./TestResult";

function useTest(connection: ListedConnection, calls: string, d: CallDraft) {
  const { data: op } = useOperation(ofAdminConnection(connection.kind, connection.name), connection.kind === "api" ? d.op : null);
  const test = useTestCall(calls);
  const [tested, setTested] = useState<Tested & { draft: CallDraft } | null>(null);
  const run = () => {
    const call = testOf(connection.kind, d, op);
    test.mutate(call, { onSuccess: (outcome) => setTested({ call, outcome, who: d.who ?? "", draft: d }) });
  };
  return { op, run, test, tested, stale: tested !== null && tested.draft !== d };
}

/** Shows what the handlers of a connection would do with one call. Nothing is sent (#3464). */
export function TestCallTab({ connection, go }: { connection: ListedConnection; go: (path: string) => void }) {
  const list = useConnectionHandlers(connection.name).data;
  const [d, setD] = useState(() => emptyDraft(connection.kind));
  const { op, run, test, tested, stale } = useTest(connection, list?.connection || connection.name, d);
  const handlers = list?.data ?? [];
  const names = useNames([tested?.who, ...handlers.flatMap((h) => h.users ?? []), ...(tested?.outcome.approvers ?? [])]);
  const result = useRef<HTMLDivElement>(null);
  useEffect(() => { if (tested) result.current?.focus(); }, [tested]);
  const back = pageOf(connection, "handlers");
  return (
    <div className="grid gap-3">
      <div>
        <Button asChild variant="link" className="px-0"><a href={inBase(back)} onClick={(e) => { e.preventDefault(); go(back); }}><ArrowLeft aria-hidden />All handlers</a></Button>
        <h2 className="text-lg font-semibold">Test a call</h2>
        <p className="text-muted-foreground">See what the handlers would do with a call. The service is not called, nobody is asked for approval, and no limit or approval is used up. If the code of a handler reads data, it does read it.</p>
      </div>
      <div className="grid items-start gap-3 xl:grid-cols-2">
        <CallForm connection={connection} d={d} op={op} set={(part) => setD((now) => ({ ...now, ...part }))} busy={test.isPending} onTest={run} />
        <div ref={result} tabIndex={-1} className="min-w-0 outline-none">
          {test.error ? <SectionCard title="What would happen"><NotLoaded small what="The test" still={test.error.message} onRetry={run} /></SectionCard>
            : tested ? <TestResult tested={tested} handlers={handlers} nameOf={(email) => names[email.toLowerCase()] ?? email} stale={stale} go={go} />
              : <SectionCard title="What would happen"><p className="text-muted-foreground">The result appears here after you press “Test”. Nothing is sent to the service.</p></SectionCard>}
        </div>
      </div>
    </div>
  );
}
