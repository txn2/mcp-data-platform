import * as React from "react";

import type { OperationRef } from "@/api/apis/operations";
import { useOperationUsedBy, type APICaller } from "@/api/admin/hooks";
import { Button } from "@/components/ui/button";
import { Loading, LoadingRows, NotLoaded } from "@/components/ui/say";
import { Callers } from "./Callers";
import { Part } from "./Part";

const FIRST = 10;

/** What breaks when the operation changes: automations, webhooks and prompts that use it. */
export function UsedByCard({ catalog, op, onNavigate }: { catalog: string; op: OperationRef; onNavigate: (path: string) => void }) {
  const { data, isPending, isError, refetch } = useOperationUsedBy(catalog, op.spec, op.id);
  return (
    <Part title="Used by">
      {isPending && <Loading label="Loading what uses it"><LoadingRows rows={3} /></Loading>}
      {isError && <NotLoaded small what="What uses it" onRetry={() => void refetch()} />}
      {data && <Some callers={data.used_by ?? []} onNavigate={onNavigate} />}
    </Part>
  );
}

function Some({ callers, onNavigate }: { callers: APICaller[]; onNavigate: (path: string) => void }) {
  const [all, setAll] = React.useState(false);
  if (callers.length === 0) return <p><b>Nothing uses this yet.</b> Calls by people and assistants are not counted here.</p>;
  return (
    <>
      <Callers callers={all ? callers : callers.slice(0, FIRST)} onNavigate={onNavigate} />
      {callers.length > FIRST && <div><Button type="button" variant="link" className="px-0" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${callers.length}`}</Button></div>}
    </>
  );
}
