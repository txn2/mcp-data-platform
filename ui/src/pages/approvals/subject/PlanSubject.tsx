import { useState } from "react";
import { ChevronLeft, ChevronRight } from "lucide-react";

import { usePlanCall, type ApprovalPlan, type PlanCall, type PlanGroup } from "@/api/portal/hooks/approvals";
import type { RequestPage } from "@/api/portal/hooks/requests";
import { IconButton } from "@/components/ui/button";
import { DocumentCard } from "@/components/ui/document-parts";
import { JsonBlock } from "@/components/ui/json";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { plural, sayCount } from "@/lib/values";
import { Reading, Unseen } from "./parts";

/** What a group of calls is, when it goes to no connection. */
const KIND: Partial<Record<PlanGroup["kind"], string>> = {
  database: "A change in the application’s own data",
  output: "A file",
  message: "A message",
  state: "Data saved for the next run",
};

/** What a run would send: how much of each kind, and one call at a time. What was recorded goes when the request ends. */
export function PlanSubject({ page }: { page: RequestPage }) {
  const { plan } = page.request;
  if (!plan) return null;
  return (
    <>
      <Groups plan={plan} waits={page.status === "pending"} />
      {page.status === "pending" && (plan.kept ? <Recorded id={page.id} calls={plan.calls} /> : <p className="text-muted-foreground">No example is available, because the content was not recorded. {plan.not_kept}</p>)}
    </>
  );
}

function Groups({ plan, waits }: { plan: ApprovalPlan; waits: boolean }) {
  return (
    <DocumentCard title={waits ? "Content to be sent" : "Requested action"} sub={plan.items === plan.calls ? undefined : `${plural(plan.calls, "call")}, ${plural(plan.items, "item")} in total`}>
      <ul>
        {plan.groups.map((g) => (
          <li key={`${g.kind} ${g.operation} ${g.connection ?? ""}`} className="flex items-center gap-4 border-b py-2 last:border-b-0">
            <span className="min-w-0 flex-1 wrap-anywhere"><b className="block font-semibold">{g.operation}</b><span className="text-xs text-muted-foreground">{g.connection ? `on ${g.connection}` : KIND[g.kind]}</span></span>
            <span className="shrink-0 text-right text-muted-foreground">{plural(g.calls, "call")}{g.items !== g.calls && `, ${plural(g.items, "item")}`}</span>
          </li>
        ))}
      </ul>
    </DocumentCard>
  );
}

const read = (text: string): { value?: unknown; raw?: string } => {
  try {
    return { value: JSON.parse(text) as unknown };
  } catch {
    return { raw: text };
  }
};

function OneCall({ title, call }: { title: string; call?: PlanCall }) {
  if (!call) return <Reading title={title} />;
  return <><JsonBlock title={title} {...read(call.arguments)} />{call.truncated && <p className="text-xs text-muted-foreground">This call is too long to show in full.</p>}</>;
}

function Recorded({ id, calls }: { id: string; calls: number }) {
  const [n, setN] = useState(1);
  const { data: call, isError, isFetching, refetch } = usePlanCall(id, n, true);
  // How many are kept is known once one was read, and stays while the next is.
  const [of, setOf] = useState(1);
  if (call && call.of !== of) setOf(call.of);
  const title = of === 1 && calls === 1 ? "The call" : `Call ${n}`;
  return (
    <>
      {of > 1 && (
        <div className="flex flex-wrap items-center gap-2 rounded-lg border bg-card px-3.5 py-2">
          <span className="flex-1 basis-50">{of < calls ? `${sayCount(of)} of ${sayCount(calls)} calls are available to preview` : `All ${sayCount(of)} calls are available to preview`}</span>
          <IconButton label="Previous call" disabled={n === 1} onClick={() => setN(n - 1)}><ChevronLeft aria-hidden /></IconButton>
          <Select value={String(n)} onValueChange={(v) => setN(Number(v))}>
            <SelectTrigger aria-label="Select a call" className="min-w-45 max-md:flex-1"><SelectValue>{call ? `${n}. ${call.operation}` : `Call ${n}`}</SelectValue></SelectTrigger>
            <SelectContent>{Array.from({ length: of }, (_, i) => <SelectItem key={i} value={String(i + 1)}>Call {i + 1}</SelectItem>)}</SelectContent>
          </Select>
          <IconButton label="Next call" disabled={n >= of} onClick={() => setN(n + 1)}><ChevronRight aria-hidden /></IconButton>
        </div>
      )}
      {isError ? <Unseen title={title} waits trying={isFetching} onAgain={() => void refetch()} /> : <OneCall key={n} title={title} call={call} />}
    </>
  );
}
